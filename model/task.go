package model

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// Generation task statuses, modeled after OpenAI's async media APIs
// (videos / background responses): queued -> in_progress -> completed|failed.
const (
	TaskStatusQueued     = "queued"
	TaskStatusInProgress = "in_progress"
	TaskStatusCompleted  = "completed"
	TaskStatusFailed     = "failed"
)

// GenerationTask is an async generation job accepted via the relay API
// (async: true). The final upstream response is stored in ResultJSON in the
// same format the synchronous endpoint would have returned.
type GenerationTask struct {
	ID           string     `json:"id" gorm:"primaryKey;size:64"`
	CallType     string     `json:"call_type" gorm:"size:16;not null"`
	Model        string     `json:"model" gorm:"size:255;not null"`
	Status       string     `json:"status" gorm:"size:16;index;not null"`
	RequestJSON  string     `json:"-" gorm:"type:text"`
	ResultJSON   string     `json:"-" gorm:"type:text"`
	ErrorMessage string     `json:"-" gorm:"type:text"`
	ApiKeyID     int        `json:"-" gorm:"index"`
	UserID       int        `json:"-" gorm:"index"`
	ApiKeyName   string     `json:"-" gorm:"size:128"`
	AppName      string     `json:"-" gorm:"size:128"`
	RequestID    string     `json:"-" gorm:"size:64"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	CompletedAt  *time.Time `json:"completed_at,omitempty"`
}

func (GenerationTask) TableName() string { return "generation_tasks" }

// NewGenerationTaskID returns a caller-facing task id such as
// "imggen_1a2b3c...". The prefix mirrors OpenAI object-id conventions.
func NewGenerationTaskID(prefix string) (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + "_" + hex.EncodeToString(b), nil
}

func CreateGenerationTask(task *GenerationTask) error {
	return DB.Create(task).Error
}

func GetGenerationTask(id string) (*GenerationTask, error) {
	var task GenerationTask
	if err := DB.First(&task, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &task, nil
}

// ListGenerationTasks returns a user's tasks of one call type, newest first.
// It backs the list endpoint of the videos API.
func ListGenerationTasks(userID int, callType string, limit int) ([]GenerationTask, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var tasks []GenerationTask
	err := DB.Where("user_id = ? AND call_type = ?", userID, callType).
		Order("created_at DESC, id DESC").Limit(limit).Find(&tasks).Error
	return tasks, err
}

func DeleteGenerationTask(id string) error {
	return DB.Delete(&GenerationTask{}, "id = ?", id).Error
}

func MarkGenerationTaskInProgress(id string) error {
	return DB.Model(&GenerationTask{}).Where("id = ?", id).Update("status", TaskStatusInProgress).Error
}

func CompleteGenerationTask(id, resultJSON string) error {
	now := time.Now()
	return DB.Model(&GenerationTask{}).Where("id = ?", id).Updates(map[string]any{
		"status":       TaskStatusCompleted,
		"result_json":  resultJSON,
		"completed_at": &now,
	}).Error
}

func FailGenerationTask(id, errorMessage string) error {
	now := time.Now()
	return DB.Model(&GenerationTask{}).Where("id = ?", id).Updates(map[string]any{
		"status":        TaskStatusFailed,
		"error_message": errorMessage,
		"completed_at":  &now,
	}).Error
}

// FailStaleGenerationTasks marks tasks that were still running when the
// gateway last stopped as failed. Task execution lives in gateway goroutines,
// so nothing will ever finish them after a restart.
func FailStaleGenerationTasks() error {
	now := time.Now()
	return DB.Model(&GenerationTask{}).
		Where("status IN ?", []string{TaskStatusQueued, TaskStatusInProgress}).
		Updates(map[string]any{
			"status":        TaskStatusFailed,
			"error_message": "task was interrupted by a gateway restart",
			"completed_at":  &now,
		}).Error
}
