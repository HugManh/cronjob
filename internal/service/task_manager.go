package service

import (
	"fmt"
	"sync"
	"time"

	"github.com/HugManh/cronjob/internal/model"
	"github.com/HugManh/cronjob/pkg/logger"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

const maxLogEntries = 50

// LogEntry represents a single task execution log
type LogEntry struct {
	Time    string `json:"time"`
	Message string `json:"message"`
}

type Task struct {
	ID      cron.EntryID
	Hash    string
	Name    string
	Execute string
	Message string
}

type TaskManager struct {
	DB    *gorm.DB
	Cron  *cron.Cron
	Tasks map[cron.EntryID]Task
	// External means RunDueTasks is called from outside, instead of Cron running in this process.
	External bool
	mu       sync.Mutex
}

func NewTaskManager(db *gorm.DB, external bool) *TaskManager {
	return &TaskManager{
		DB:       db,
		Cron:     cron.New(cron.WithSeconds()),
		Tasks:    make(map[cron.EntryID]Task),
		External: external,
	}
}

// AddLog stores a log entry for a task hash, keeping only the last maxLogEntries
func (tm *TaskManager) AddLog(hash, message string) {
	if err := addTaskLog(tm.DB, hash, message, time.Now()); err != nil {
		logger.Errorf("store log for task %s: %v", hash, err)
	}
}

func addTaskLog(db *gorm.DB, hash, message string, now time.Time) error {
	entry := model.TaskLog{TaskHash: hash, Message: message, CreatedAt: now}
	if err := db.Create(&entry).Error; err != nil {
		return err
	}
	return db.Exec(`DELETE FROM task_logs WHERE task_hash = ? AND id <= (
		SELECT id FROM task_logs WHERE task_hash = ? ORDER BY id DESC OFFSET ? LIMIT 1
	)`, hash, hash, maxLogEntries).Error
}

// GetLogs returns log entries for a given task hash (most recent first)
func (tm *TaskManager) GetLogs(hash string) ([]LogEntry, error) {
	var logs []model.TaskLog
	if err := tm.DB.Where("task_hash = ?", hash).Order("id DESC").Limit(maxLogEntries).Find(&logs).Error; err != nil {
		return nil, err
	}
	result := make([]LogEntry, len(logs))
	for i, entry := range logs {
		result[i] = LogEntry{
			Time:    entry.CreatedAt.In(vietnamTime).Format("2006-01-02 15:04:05"),
			Message: entry.Message,
		}
	}
	return result, nil
}

const invalidTaskCode = "000001"

func (tm *TaskManager) Startup(db *gorm.DB) error {
	var tasks []model.Task
	if err := db.Where("active = ?", true).Find(&tasks).Error; err != nil {
		logger.Errorf("failed to load tasks from DB: %v", err)
		return err
	}

	for _, t := range tasks {
		logger.Infof("loading task from DB: name=%s execute=%s hash=%s", t.Name, t.Execute, t.Hash)
		_, err := tm.RegisterTask(t.Hash, t.Name, t.Execute, t.Message)
		if err != nil {
			logger.Warnf("failed to add task %s: %v", t.Name, err)
			if err := db.Model(&model.Task{}).
				Where("id = ?", t.ID).
				Updates(map[string]interface{}{
					"active": false,
					"code":   invalidTaskCode,
				}).Error; err != nil {
				logger.Errorf("failed to update task %s to inactive: %v", t.Name, err)
			}
		}
	}

	return nil
}

// RegisterTask adds a task to the cron scheduler and wires up log capture
func (tm *TaskManager) RegisterTask(hash, name, execute, message string) (cron.EntryID, error) {
	if tm.External {
		// RunDueTasks reads active tasks from the database, so only check the expression.
		_, err := taskScheduleParser.Parse(execute)
		return 0, err
	}
	tm.mu.Lock()
	defer tm.mu.Unlock()

	// Check for duplicate hash
	for _, task := range tm.Tasks {
		if task.Hash == hash {
			return 0, fmt.Errorf("task name '%s' already exists", name)
		}
	}

	id, err := tm.Cron.AddFunc(execute, func() {
		msg := fmt.Sprintf("[TASK %s][%s] %s", hash, name, message)
		logger.Info(msg)
		tm.AddLog(hash, message)
	})
	if err != nil {
		return 0, err
	}

	tm.Tasks[id] = Task{
		ID:      id,
		Hash:    hash,
		Name:    name,
		Execute: execute,
		Message: message,
	}

	logger.Infof("registered task: %s | %s", name, execute)
	return id, nil
}

// RemoveTaskFromCronByHash removes a task from the cron scheduler by its hash
func (tm *TaskManager) RemoveTaskFromCronByHash(taskHash string) error {
	if tm.External {
		return nil
	}
	tm.mu.Lock()
	defer tm.mu.Unlock()

	for id, t := range tm.Tasks {
		if t.Hash == taskHash {
			logger.Infof("checking task: %v against %s", t, taskHash)
			tm.Cron.Remove(id)
			delete(tm.Tasks, id)
			logger.Infof("removed task with hash %s from cron", taskHash)
			return nil
		}
	}

	logger.Infof("task with hash %s not found in cron", taskHash)
	return fmt.Errorf("task with hash %s not found in cron", taskHash)
}
