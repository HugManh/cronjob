package service

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HugManh/cronjob/internal/model"
	"gorm.io/gorm"
)

const maxPlanNote = 1000
const addPlanUsage = "Cú pháp: /addgoi Tên gói | DD/MM/YYYY | số suất | ghi chú (tùy chọn)"
const telegramHelp = "/addgoi — Thêm gói AI và bật nhắc hạn\n/goiai — Xem mã gói và lịch nhắc\n/gionhac MÃ_GÓI HH:MM — Đổi giờ nhắc (giờ Việt Nam)\n/lichnhac MÃ_GÓI SỐ_NGÀY motlan|lap — Đổi mốc và lặp lịch nhắc\n/ghichu MÃ_GÓI nội dung — Xem hoặc sửa ghi chú\n\n" + addPlanUsage

func (update telegramUpdate) handle(tx *gorm.DB, bot model.TelegramBot, now time.Time, send func(string) error) error {
	message := update.Message
	if message.Chat.Type != "private" || message.Chat.ID <= 0 || message.From.IsBot {
		return nil
	}
	text := strings.TrimSpace(message.Text)
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	command, recipient, addressed := strings.Cut(words[0], "@")
	// Only commands are addressed to a bot. Other text may start with an email address.
	if strings.HasPrefix(command, "/") && addressed && !strings.EqualFold(recipient, bot.Username) {
		return nil
	}
	chatID := message.Chat.ID
	switch command {
	case "/start":
		return send(bot.Welcome + "\n\n" + telegramHelp)
	case "/addgoi":
		input := strings.TrimSpace(text[len(words[0]):])
		if input == "" {
			exampleDate := now.In(vietnamTime).AddDate(0, 1, 0).Format("02/01/2006")
			return send(addPlanUsage + "\nVí dụ: /addgoi ChatGPT Business | " + exampleDate +
				" | 5\n\nHãy dùng ngày gia hạn bạn đã kiểm tra. Bot sẽ bật nhắc hạn trong chat này.")
		}
		plan, err := parseTelegramPlan(input, now)
		if err != nil {
			return send(err.Error() + "\n\n" + addPlanUsage)
		}
		plan.TelegramBotID, plan.TelegramChatID = &bot.ID, &chatID
		// Roll back the insert if a transient Telegram error leaves this update pending.
		return tx.Transaction(func(save *gorm.DB) error {
			if err := save.Create(&plan).Error; err != nil {
				return err
			}
			if err := CreateSubscriptionScheduleFromPlan(save, plan); err != nil {
				return err
			}
			return send(telegramPlanConfirmation(plan))
		})
	case "/goiai":
		return sendTelegramPlans(tx, bot.ID, chatID, send)
	case "/chatid":
		return send(fmt.Sprintf("Chat ID của bạn: %d", chatID))
	case "/gionhac":
		return setTelegramReminderTime(tx, bot.ID, chatID, words[1:], send)
	case "/lichnhac":
		return setTelegramReminderSchedule(tx, bot.ID, chatID, words[1:], send)
	case "/ghichu":
		return setTelegramPlanNote(tx, bot.ID, chatID, strings.TrimSpace(text[len(words[0]):]), send)
	case "/cancel":
		if err := deleteTelegramPlanDraft(tx, bot.ID, chatID); err != nil {
			return err
		}
		return send("Đã hủy thêm gói.")
	default:
		if !strings.HasPrefix(command, "/") {
			return completeTelegramPlanDraft(tx, bot.ID, chatID, text, now, send)
		}
		return send(telegramHelp)
	}
}

func parseTelegramPlan(input string, now time.Time) (model.Subscription, error) {
	fields := strings.SplitN(input, "|", 4)
	if len(fields) < 3 {
		return model.Subscription{}, errors.New("Cần nhập tên gói, ngày gia hạn và số suất.")
	}
	plan := model.Subscription{
		Name: strings.TrimSpace(fields[0]), Active: true, Confirmed: true,
		ReminderTime: model.DefaultReminderTime, ReminderLeadDays: model.DefaultReminderLeadDays,
	}
	if len(fields) == 4 {
		plan.Note = strings.TrimSpace(fields[3])
	}
	seats, err := strconv.ParseInt(strings.TrimSpace(fields[2]), 10, 32)
	if plan.Name == "" || utf8.RuneCountInString(plan.Name) > 150 || utf8.RuneCountInString(plan.Note) > maxPlanNote ||
		strings.ContainsRune(plan.Name+plan.Note, 0) || err != nil || seats < 1 {
		return model.Subscription{}, errors.New("Tên gói tối đa 150 ký tự, ghi chú tối đa 1000 ký tự và số suất phải là số nguyên dương.")
	}
	date := strings.TrimSpace(fields[1])
	expiry, err := time.Parse("02/01/2006", date)
	if err != nil {
		expiry, err = time.Parse(time.DateOnly, date)
	}
	y, m, d := now.In(vietnamTime).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	if err != nil || !expiry.After(today) {
		return model.Subscription{}, errors.New("Ngày gia hạn phải ở tương lai và có định dạng DD/MM/YYYY hoặc YYYY-MM-DD.")
	}
	plan.ExpiresOn, plan.Seats = expiry, int(seats)
	return plan, nil
}

func sendTelegramPlans(tx *gorm.DB, botID, chatID int64, send func(string) error) error {
	const limit = 10
	var plans []model.Subscription
	if err := tx.Table("subscriptions AS plan").Select(`
			plan.id, plan.name, plan.expires_on, plan.seats, plan.note, schedule.active,
			schedule.clock AS reminder_time, schedule.lead_days AS reminder_lead_days,
			schedule.repeat_daily AS reminder_repeat_daily`).
		Joins("JOIN subscription_schedules AS schedule ON schedule.legacy_subscription_id = plan.id").
		Where("plan.telegram_bot_id = ? AND plan.telegram_chat_id = ?", botID, chatID).
		Order("schedule.active DESC, plan.expires_on, plan.id").Limit(limit + 1).Scan(&plans).Error; err != nil {
		return err
	}
	if len(plans) == 0 {
		return send("Bạn chưa thêm gói nào trong chat này. Gửi /addgoi để bắt đầu.")
	}
	lines := []string{"Các gói AI trong chat này"}
	for _, plan := range plans[:min(len(plans), limit)] {
		status := telegramReminderSchedule(plan.ReminderLeadDays, plan.ReminderRepeatDaily)
		if !plan.Active {
			status = "đã tắt nhắc"
		}
		lines = append(lines, fmt.Sprintf("• #%d %s · %s · %d suất · %s (VN) · %s", plan.ID, plan.Name,
			plan.ExpiresOn.Format("02/01/2006"), plan.Seats, plan.ReminderTime, status))
		if plan.Note != "" {
			lines = append(lines, "   Ghi chú: "+shortNote(plan.Note))
		}
	}
	if len(plans) > limit {
		lines = append(lines, "Đang hiển thị 10 gói đầu tiên.")
	}
	return send(strings.Join(lines, "\n"))
}

// shortNote keeps a list of plans within Telegram's message size limit.
func shortNote(note string) string {
	const limit = 100
	short := []rune(strings.Join(strings.Fields(note), " "))
	if len(short) > limit {
		return string(short[:limit]) + "…"
	}
	return string(short)
}

func telegramReminderSchedule(days int, repeat bool) string {
	if repeat && days > 1 {
		return fmt.Sprintf("Lặp hằng ngày từ trước %d ngày, dừng trước 1 ngày", days)
	}
	return fmt.Sprintf("Nhắc một lần trước %d ngày", days)
}

// setTelegramPlanNote replaces the note of a plan, or shows it when input holds only the plan ID.
func setTelegramPlanNote(tx *gorm.DB, botID, chatID int64, input string, send func(string) error) error {
	const usage = "Dùng /goiai để xem mã gói, sau đó gửi /ghichu MÃ_GÓI nội dung. Nội dung mới thay ghi chú cũ và có thể có nhiều dòng.\n\nVí dụ: /ghichu 1 Người dùng: an@example.com, binh@example.com"
	words := strings.Fields(input)
	if len(words) == 0 {
		return send(usage)
	}
	id, err := strconv.ParseUint(strings.TrimPrefix(words[0], "#"), 10, 63)
	if err != nil || id == 0 {
		return send(usage)
	}
	owned := tx.Model(&model.Subscription{}).Where("id = ? AND telegram_bot_id = ? AND telegram_chat_id = ?", id, botID, chatID)
	note := strings.TrimSpace(input[len(words[0]):])
	if note == "" {
		var plan model.Subscription
		result := owned.Find(&plan)
		switch {
		case result.Error != nil:
			return result.Error
		case result.RowsAffected == 0:
			return send("Không tìm thấy gói này trong chat.")
		case plan.Note == "":
			return send(fmt.Sprintf("Gói #%d chưa có ghi chú. Gửi /ghichu %d nội dung để thêm.", id, id))
		}
		return send(fmt.Sprintf("Ghi chú gói #%d %s\n%s", id, plan.Name, plan.Note))
	}
	if utf8.RuneCountInString(note) > maxPlanNote || strings.ContainsRune(note, 0) {
		return send("Ghi chú tối đa 1000 ký tự.")
	}
	return tx.Transaction(func(save *gorm.DB) error {
		result := save.Model(&model.Subscription{}).
			Where("id = ? AND telegram_bot_id = ? AND telegram_chat_id = ?", id, botID, chatID).Update("note", note)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return send("Không tìm thấy gói này trong chat.")
		}
		return send(fmt.Sprintf("Đã lưu ghi chú gói #%d.\n%s", id, note))
	})
}

func setTelegramReminderTime(tx *gorm.DB, botID, chatID int64, args []string, send func(string) error) error {
	const usage = "Dùng /goiai để xem mã gói, sau đó gửi /gionhac MÃ_GÓI HH:MM (giờ Việt Nam)."
	if len(args) != 2 {
		return send(usage)
	}
	id, idErr := strconv.ParseUint(strings.TrimPrefix(args[0], "#"), 10, 63)
	clock, timeErr := model.ParseReminderTime(args[1])
	if idErr != nil || id == 0 || timeErr != nil {
		return send(usage)
	}
	return updateTelegramReminder(tx, botID, chatID, id, map[string]any{"clock": clock},
		fmt.Sprintf("Đã đặt giờ nhắc gói #%d vào %s (giờ Việt Nam).", id, clock), send)
}

func setTelegramReminderSchedule(tx *gorm.DB, botID, chatID int64, args []string, send func(string) error) error {
	const usage = "Ví dụ: /lichnhac 12 3 lap để nhắc mỗi ngày từ trước 3 ngày, hoặc /lichnhac 12 3 motlan để chỉ nhắc một lần. Số ngày phải từ 1 trở lên."
	if len(args) != 3 {
		return send(usage)
	}
	id, idErr := strconv.ParseUint(strings.TrimPrefix(args[0], "#"), 10, 63)
	days, daysErr := strconv.ParseInt(args[1], 10, 32)
	if idErr != nil || id == 0 || daysErr != nil || days < 1 || (args[2] != "lap" && args[2] != "motlan") {
		return send(usage)
	}
	repeat := args[2] == "lap"
	return updateTelegramReminder(tx, botID, chatID, id, map[string]any{
		"lead_days": int(days), "repeat_daily": repeat,
	}, fmt.Sprintf("Đã cập nhật lịch gói #%d. %s.", id, telegramReminderSchedule(int(days), repeat)), send)
}

func updateTelegramReminder(tx *gorm.DB, botID, chatID int64, id uint64, fields map[string]any, confirmation string, send func(string) error) error {
	return tx.Transaction(func(save *gorm.DB) error {
		result := save.Model(&model.SubscriptionSchedule{}).
			Where("legacy_subscription_id IN (?)", save.Model(&model.Subscription{}).
				Select("id").Where("id = ? AND telegram_bot_id = ? AND telegram_chat_id = ?", id, botID, chatID)).
			Updates(fields)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return send("Không tìm thấy gói này trong chat.")
		}
		return send(confirmation)
	})
}
