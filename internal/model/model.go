package model

import (
	"database/sql"
	"encoding/json"
	"time"
)

type User struct {
	ID           int64     `json:"id"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	Level        string    `json:"level"`
	ReplyLang    string    `json:"reply_lang"`
	VoiceEnabled bool      `json:"voice_enabled"`
	CreatedAt    time.Time `json:"created_at"`
}

type Conversation struct {
	ID        int64          `json:"id"`
	UserID    int64          `json:"user_id"`
	Scenario  string         `json:"scenario"`
	Summary   sql.NullString `json:"summary"`
	CreatedAt time.Time      `json:"created_at"`
}

type Message struct {
	ID             int64           `json:"id"`
	ConversationID int64           `json:"conversation_id"`
	Role           string          `json:"role"`
	Content        string          `json:"content"`
	Corrections    json.RawMessage `json:"corrections,omitempty"`
	Translation    sql.NullString  `json:"translation"`
	CreatedAt      time.Time       `json:"created_at"`
}

type DailyProgress struct {
	UserID      int64     `json:"user_id"`
	Day         time.Time `json:"day"`
	Exchanges   int       `json:"exchanges"`
	Corrections int       `json:"corrections"`
	Streak      int       `json:"streak"`
	Completed   bool      `json:"completed"`
}

type DictionaryCache struct {
	Word      string          `json:"word"`
	Payload   json.RawMessage `json:"payload"`
	UpdatedAt time.Time       `json:"updated_at"`
}

type Scenario struct {
	ID            string `json:"id"`
	TitleEN       string `json:"title_en"`
	TitleID       string `json:"title_id"`
	OpeningPrompt string `json:"opening_prompt"`
	SystemPrompt  string `json:"system_prompt"`
	Level         string `json:"level"`
}
