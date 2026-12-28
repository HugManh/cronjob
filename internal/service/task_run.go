package service

import (
	"context"
	"time"

	"github.com/HugManh/cronjob/internal/model"
	"github.com/HugManh/cronjob/pkg/logger"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const taskRunState = "tasks_checked_at"

// taskScheduleParser accepts the same expressions as cron.WithSeconds.
var taskScheduleParser = cron.NewParser(cron.Second | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// RunDueTasks runs every active task that came due since the previous call.
// A task that came due several times in between runs once.
func (tm *TaskManager) RunDueTasks(ctx context.Context, now time.Time) error {
	return tm.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		first := model.AppState{Key: taskRunState, Value: now.Format(time.RFC3339Nano)}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&first).Error; err != nil {
			return err
		}
		// The row lock makes overlapping calls run one after another.
		var state model.AppState
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("key = ?", taskRunState).Take(&state).Error; err != nil {
			return err
		}
		last, err := time.Parse(time.RFC3339Nano, state.Value)
		if err != nil {
			return err
		}
		if !now.After(last) {
			return nil
		}

		var tasks []model.Task
		if err := tx.Where("active").Order("id").Find(&tasks).Error; err != nil {
			return err
		}
		for _, task := range tasks {
			schedule, err := taskScheduleParser.Parse(task.Execute)
			if err != nil {
				logger.Warnf("disabling task %d with invalid schedule: %v", task.ID, err)
				if err := tx.Model(&model.Task{}).Where("id = ?", task.ID).
					Updates(map[string]any{"active": false, "code": invalidTaskCode}).Error; err != nil {
					return err
				}
				continue
			}
			// Times before the last change belong to the previous schedule.
			since := last
			if task.UpdatedAt.After(since) {
				since = task.UpdatedAt
			}
			if !taskDue(schedule, since, now) {
				continue
			}
			logger.Infof("[TASK %s][%s] %s", task.Hash, task.Name, task.Message)
			if err := addTaskLog(tx, task.Hash, task.Message, now); err != nil {
				return err
			}
		}
		return tx.Model(&state).Update("value", now.Format(time.RFC3339Nano)).Error
	})
}

// LastRun returns when RunDueTasks last finished, or the zero time before the first run.
func (tm *TaskManager) LastRun(ctx context.Context) (time.Time, error) {
	var state model.AppState
	query := tm.DB.WithContext(ctx).Where("key = ?", taskRunState).Limit(1).Find(&state)
	if query.Error != nil || query.RowsAffected == 0 {
		return time.Time{}, query.Error
	}
	return time.Parse(time.RFC3339Nano, state.Value)
}

// taskDue reports whether the schedule has a run in (since, now], in Vietnam time.
func taskDue(schedule cron.Schedule, since, now time.Time) bool {
	if !now.After(since) {
		return false
	}
	if every, ok := schedule.(cron.ConstantDelaySchedule); ok {
		// Count intervals from a fixed point, because Next would restart the delay on each check.
		return now.UnixNano()/int64(every.Delay) > since.UnixNano()/int64(every.Delay)
	}
	next := schedule.Next(since.In(vietnamTime))
	return !next.IsZero() && !next.After(now)
}
