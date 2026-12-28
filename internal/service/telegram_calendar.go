package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/HugManh/cronjob/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type telegramButton struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}

type telegramKeyboard [][]telegramButton

var clockLikePattern = regexp.MustCompile(`(?i)^\d{1,2}\s*(h|g|giờ|am|pm|:)\s*\d{0,2}\s*(am|pm|phút|p)?$`)

const draftPlanUsage = "Mẫu: Tên gói | số suất | giờ nhắc | ghi chú\nGiờ nhắc (giờ Việt Nam) và ghi chú không bắt buộc. Ghi chú có thể có nhiều dòng.\n\n" +
	"Ví dụ: ChatGPT Business | 5 | 19:30 | Người dùng: an@example.com, binh@example.com"

var planMenu = telegramKeyboard{
	{{"Thêm gói AI", "plan:new"}, {"Gói của tôi", "plan:list"}},
	{{"Cài lịch nhắc", "plan:time"}},
}

func (update telegramUpdate) handleInteraction(ctx context.Context, tx *gorm.DB, client *http.Client, endpoint string, bot model.TelegramBot, now time.Time) error {
	message := update.Message
	if update.Callback != nil {
		message = update.Callback.Message
	}
	if message.Chat.Type != "private" || message.Chat.ID <= 0 {
		return nil
	}

	request := func(method string, payload map[string]any) error {
		var result json.RawMessage
		err := telegramRequest(ctx, client, endpoint+"/"+method, payload, &result)
		if errors.Is(err, telegramHTTPError(400)) || errors.Is(err, telegramHTTPError(403)) {
			return nil
		}
		return err
	}
	send := func(reply string) error {
		err := sendTelegram(ctx, client, endpoint+"/sendMessage", strconv.FormatInt(message.Chat.ID, 10), reply)
		if errors.Is(err, telegramHTTPError(400)) || errors.Is(err, telegramHTTPError(403)) {
			return nil
		}
		return err
	}
	show := func(text string, keyboard telegramKeyboard, edit bool) error {
		payload := map[string]any{
			"chat_id":      message.Chat.ID,
			"text":         text,
			"reply_markup": map[string]telegramKeyboard{"inline_keyboard": keyboard},
		}
		if edit {
			payload["message_id"] = message.ID
			return request("editMessageText", payload)
		}
		return request("sendMessage", payload)
	}

	today := now.In(vietnamTime)
	year, month, day := today.Date()
	today = time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	firstMonth := today.AddDate(0, 0, 1-today.Day())
	if cb := update.Callback; cb != nil {
		if cb.From.ID != message.Chat.ID || message.ID == 0 {
			return nil
		}
		if err := request("answerCallbackQuery", map[string]any{"callback_query_id": cb.ID}); err != nil {
			return err
		}
		switch {
		case cb.Data == "plan:new":
			return show("Chọn ngày gia hạn gói AI", planCalendar(firstMonth, today), false)
		case cb.Data == "plan:list":
			return sendTelegramPlans(tx, bot.ID, message.Chat.ID, send)
		case cb.Data == "plan:time":
			return send("Bấm Gói của tôi để xem mã gói.\n/gionhac MÃ_GÓI HH:MM — Đổi giờ nhắc\n/lichnhac MÃ_GÓI SỐ_NGÀY motlan|lap — Chọn nhắc một lần hoặc lặp hằng ngày")
		case cb.Data == "plan:cancel":
			if err := deleteTelegramPlanDraft(tx, bot.ID, message.Chat.ID); err != nil {
				return err
			}
			return show("Đã hủy thêm gói.", planMenu, true)
		case strings.HasPrefix(cb.Data, "plan:month:"):
			target, err := time.Parse("2006-01", strings.TrimPrefix(cb.Data, "plan:month:"))
			if err != nil || target.Before(firstMonth) {
				return nil
			}
			return show("Chọn ngày gia hạn gói AI", planCalendar(target, today), true)
		case strings.HasPrefix(cb.Data, "plan:date:"):
			date, err := time.Parse(time.DateOnly, strings.TrimPrefix(cb.Data, "plan:date:"))
			if err != nil || !date.After(today) {
				return show("Ngày gia hạn phải sau hôm nay.", planCalendar(firstMonth, today), true)
			}
			draft := model.TelegramPlanDraft{BotID: bot.ID, ChatID: message.Chat.ID, ExpiresOn: date}
			return tx.Transaction(func(save *gorm.DB) error {
				if err := save.Clauses(clause.OnConflict{
					Columns:   []clause.Column{{Name: "bot_id"}, {Name: "chat_id"}},
					DoUpdates: clause.AssignmentColumns([]string{"expires_on"}),
				}).Create(&draft).Error; err != nil {
					return err
				}
				return show("Đã chọn "+date.Format("02/01/2006")+". Gửi thông tin gói theo mẫu bên dưới.\n\n"+draftPlanUsage,
					telegramKeyboard{{{"Hủy", "plan:cancel"}}}, true)
			})
		default:
			return nil
		}
	}

	words := strings.Fields(message.Text)
	if len(words) > 0 && !message.From.IsBot {
		command, recipient, addressed := strings.Cut(words[0], "@")
		if !addressed || strings.EqualFold(recipient, bot.Username) {
			switch {
			case command == "/start":
				return show(bot.Welcome+"\n\nChọn một thao tác bên dưới.", planMenu, false)
			case command == "/help":
				return show(telegramHelp, planMenu, false)
			case command == "/addgoi" && len(words) == 1:
				return show("Chọn ngày gia hạn gói AI", planCalendar(firstMonth, today), false)
			}
		}
	}
	return update.handle(tx, bot, now, send)
}

func planCalendar(month, today time.Time) telegramKeyboard {
	noAction := "plan:noop"
	rows := telegramKeyboard{{{month.Format("01/2006"), noAction}}}
	var labels []telegramButton
	for _, label := range []string{"T2", "T3", "T4", "T5", "T6", "T7", "CN"} {
		labels = append(labels, telegramButton{label, noAction})
	}
	rows = append(rows, labels)
	var week []telegramButton
	for i := 0; i < (int(month.Weekday())+6)%7; i++ {
		week = append(week, telegramButton{"·", noAction})
	}
	for date := month; date.Month() == month.Month(); date = date.AddDate(0, 0, 1) {
		data := noAction
		if date.After(today) {
			data = "plan:date:" + date.Format(time.DateOnly)
		}
		week = append(week, telegramButton{strconv.Itoa(date.Day()), data})
		if len(week) == 7 {
			rows = append(rows, week)
			week = nil
		}
	}
	if len(week) != 0 {
		for len(week) < 7 {
			week = append(week, telegramButton{"·", noAction})
		}
		rows = append(rows, week)
	}
	nav := []telegramButton{{"Hủy", "plan:cancel"}}
	if previous := month.AddDate(0, -1, 0); !previous.Before(today.AddDate(0, 0, 1-today.Day())) {
		nav = append([]telegramButton{{"‹", "plan:month:" + previous.Format("2006-01")}}, nav...)
	}
	if next := month.AddDate(0, 1, 0); next.Year() <= 9999 {
		nav = append(nav, telegramButton{"›", "plan:month:" + next.Format("2006-01")})
	}
	rows = append(rows, nav)
	return rows
}

func deleteTelegramPlanDraft(tx *gorm.DB, botID, chatID int64) error {
	return tx.Where("bot_id = ? AND chat_id = ?", botID, chatID).Delete(&model.TelegramPlanDraft{}).Error
}

func completeTelegramPlanDraft(tx *gorm.DB, botID, chatID int64, text string, now time.Time, send func(string) error) error {
	var draft model.TelegramPlanDraft
	query := tx.Where("bot_id = ? AND chat_id = ?", botID, chatID).Find(&draft)
	if query.Error != nil {
		return query.Error
	}
	if query.RowsAffected == 0 {
		return send(telegramHelp)
	}
	fields := strings.SplitN(text, "|", 4)
	if len(fields) < 2 {
		return send(draftPlanUsage + "\n\nGửi /cancel để hủy.")
	}
	clock, note := "", ""
	if len(fields) > 2 {
		clock = strings.TrimSpace(fields[2])
	}
	if len(fields) > 3 {
		note = strings.TrimSpace(fields[3])
	} else if strings.ContainsFunc(clock, unicode.IsLetter) && !looksLikeClock(clock) {
		// The time was left out: Tên gói | số suất | ghi chú
		clock, note = "", clock
	}
	plan, err := parseTelegramPlan(strings.Join([]string{fields[0], draft.ExpiresOn.Format(time.DateOnly), fields[1], note}, "|"), now)
	if err != nil {
		return send(err.Error() + " Gửi /addgoi để chọn lại ngày hoặc /cancel để hủy.")
	}
	if clock != "" {
		plan.ReminderTime, err = model.ParseReminderTime(clock)
		if err != nil {
			return send("Giờ nhắc phải theo định dạng HH:MM.\n\n" + draftPlanUsage)
		}
	}
	plan.TelegramBotID, plan.TelegramChatID = &botID, &chatID
	return tx.Transaction(func(save *gorm.DB) error {
		if err := save.Create(&plan).Error; err != nil {
			return err
		}
		if err := CreateSubscriptionScheduleFromPlan(save, plan); err != nil {
			return err
		}
		if err := deleteTelegramPlanDraft(save, botID, chatID); err != nil {
			return err
		}
		return send(telegramPlanConfirmation(plan))
	})
}

func telegramPlanConfirmation(plan model.Subscription) string {
	text := fmt.Sprintf("✅ Đã lưu #%d %s\nGia hạn: %s · %d suất\nGiờ nhắc: %s (Việt Nam)\n%s.",
		plan.ID, plan.Name, plan.ExpiresOn.Format("02/01/2006"), plan.Seats, plan.ReminderTime,
		telegramReminderSchedule(plan.ReminderLeadDays, plan.ReminderRepeatDaily))
	if plan.Note != "" {
		text += "\nGhi chú: " + plan.Note
	}
	return text
}

// looksLikeClock recognizes times such as 19h30 or 7 giờ, which should be corrected instead of saved as a note.
func looksLikeClock(value string) bool {
	return clockLikePattern.MatchString(value)
}
