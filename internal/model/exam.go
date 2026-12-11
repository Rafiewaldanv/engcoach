package model

import (
	"encoding/json"
	"time"
)

type Exam struct {
	ID       string   `json:"id" db:"id"`
	Name     string   `json:"name" db:"name"`
	Sections []string `json:"sections" db:"sections"`
}

type Question struct {
	ID         int64           `json:"id" db:"id"`
	ExamID     string          `json:"exam_id" db:"exam_id"`
	Section    string          `json:"section" db:"section"`
	TaskType   string          `json:"task_type" db:"task_type"`
	Difficulty string          `json:"difficulty" db:"difficulty"`
	Payload    json.RawMessage `json:"payload" db:"payload"`
	Tags       []string        `json:"tags" db:"tags"`
	CreatedAt  time.Time       `json:"created_at" db:"created_at"`
}

type Attempt struct {
	ID          int64           `json:"id" db:"id"`
	UserID      int64           `json:"user_id" db:"user_id"`
	QuestionID  int64           `json:"question_id" db:"question_id"`
	Section     string          `json:"section" db:"section"`
	Answer      string          `json:"answer" db:"answer"`
	IsCorrect   bool            `json:"is_correct" db:"is_correct"`
	Score       float64         `json:"score" db:"score"`
	Feedback    json.RawMessage `json:"feedback" db:"feedback"`
	DurationSec int             `json:"duration_sec" db:"duration_sec"`
	CreatedAt   time.Time       `json:"created_at" db:"created_at"`
}

type Placement struct {
	ID            int64           `json:"id" db:"id"`
	UserID        int64           `json:"user_id" db:"user_id"`
	ExamID        string          `json:"exam_id" db:"exam_id"`
	EstimatedBand float64         `json:"estimated_band" db:"estimated_band"`
	WeaknessMap   json.RawMessage `json:"weakness_map" db:"weakness_map"`
	Answers       json.RawMessage `json:"answers" db:"answers"`
	CreatedAt     time.Time       `json:"created_at" db:"created_at"`
}

type MockTest struct {
	ID         int64           `json:"id" db:"id"`
	UserID     int64           `json:"user_id" db:"user_id"`
	ExamID     string          `json:"exam_id" db:"exam_id"`
	StartedAt  time.Time       `json:"started_at" db:"started_at"`
	FinishedAt *time.Time      `json:"finished_at,omitempty" db:"finished_at"`
	TotalScore float64         `json:"total_score" db:"total_score"`
	Breakdown  json.RawMessage `json:"breakdown" db:"breakdown"`
	Status     string          `json:"status" db:"status"`
}

type StudyPlan struct {
	ID         int64           `json:"id" db:"id"`
	UserID     int64           `json:"user_id" db:"user_id"`
	ExamID     string          `json:"exam_id" db:"exam_id"`
	TargetBand float64         `json:"target_band" db:"target_band"`
	Weeks      int             `json:"weeks" db:"weeks"`
	Plan       json.RawMessage `json:"plan" db:"plan"`
	Active     bool            `json:"active" db:"active"`
	CreatedAt  time.Time       `json:"created_at" db:"created_at"`
}
