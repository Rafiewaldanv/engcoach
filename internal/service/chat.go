package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/username/engcoach/internal/prompt"
	"github.com/username/engcoach/internal/service/llm"
)

var ErrConversationNotFound = errors.New("percakapan tidak ditemukan")

type ChatService struct {
	db    *pgxpool.Pool
	llm   llm.Client
	daily *DailyService
}

func NewChatService(db *pgxpool.Pool, llmClient llm.Client, dailySvc *DailyService) *ChatService {
	return &ChatService{
		db:    db,
		llm:   llmClient,
		daily: dailySvc,
	}
}

type StreamEvent struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

type CorrectionItem struct {
	Wrong    string `json:"wrong"`
	Correct  string `json:"correct"`
	Category string `json:"category"` // grammar | vocab | spelling
	ExplEN   string `json:"expl_en"`
	ExplID   string `json:"expl_id"`
}

type llmChatOutput struct {
	Reply         string           `json:"reply"`
	TranslationID string           `json:"translation_id"`
	Corrections   []CorrectionItem `json:"corrections"`
	FollowUp      string           `json:"follow_up"`
}

type HistoryMessage struct {
	ID             int64            `json:"id"`
	ConversationID int64            `json:"conversation_id"`
	Role           string           `json:"role"`
	Content        string           `json:"content"`
	Corrections    []CorrectionItem `json:"corrections,omitempty"`
	Translation    string           `json:"translation,omitempty"`
	CreatedAt      time.Time        `json:"created_at"`
}

func (s *ChatService) SendMessage(ctx context.Context, userID, conversationID int64, scenario, userMessage string, initiate bool) (<-chan StreamEvent, <-chan error) {
	eventCh := make(chan StreamEvent, 8)
	errCh := make(chan error, 1)

	go func() {
		defer close(eventCh)
		defer close(errCh)

		userMessage = strings.TrimSpace(userMessage)
		if !initiate && userMessage == "" {
			errCh <- fmt.Errorf("pesan tidak boleh kosong")
			return
		}

		// 1. Ambil preferensi bahasa user
		replyLang, level := "mix", "beginner"
		_ = s.db.QueryRow(ctx, `SELECT reply_lang, level FROM users WHERE id = $1`, userID).Scan(&replyLang, &level)

		// 2. Buat conversation baru jika conversationID == 0, atau validasi kepemilikan
		scenarioID := strings.TrimSpace(scenario)
		if conversationID == 0 {
			if scenarioID == "" {
				scenarioID = "free_chat"
			}
			err := s.db.QueryRow(ctx, `
                INSERT INTO conversations (user_id, scenario)
                VALUES ($1, $2)
                RETURNING id
            `, userID, scenarioID).Scan(&conversationID)
			if err != nil {
				errCh <- fmt.Errorf("gagal membuat percakapan baru: %w", err)
				return
			}
		} else {
			err := s.db.QueryRow(ctx, `
                SELECT scenario FROM conversations WHERE id = $1 AND user_id = $2
            `, conversationID, userID).Scan(&scenarioID)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					errCh <- ErrConversationNotFound
					return
				}
				errCh <- fmt.Errorf("gagal memverifikasi percakapan: %w", err)
				return
			}
		}

		// Ambil metadata skenario jika ada
		var scenarioTitle, openingPrompt, scenarioSystemPrompt string
		_ = s.db.QueryRow(ctx, `
            SELECT title_en, opening_prompt, system_prompt
            FROM scenarios
            WHERE id = $1
        `, scenarioID).Scan(&scenarioTitle, &openingPrompt, &scenarioSystemPrompt)

		// 3. Load 20 pesan terakhir dari DB (urut lama -> baru)
		rows, err := s.db.Query(ctx, `
            SELECT role, content
            FROM (
                SELECT id, role, content
                FROM messages
                WHERE conversation_id = $1
                ORDER BY id DESC
                LIMIT 20
            ) sub
            ORDER BY id ASC
        `, conversationID)
		if err != nil {
			errCh <- fmt.Errorf("gagal memuat riwayat pesan: %w", err)
			return
		}

		var history []llm.ChatMessage
		for rows.Next() {
			var m llm.ChatMessage
			if err := rows.Scan(&m.Role, &m.Content); err == nil {
				history = append(history, m)
			}
		}
		rows.Close()

		// 4. Susun messages: system + history + user/opening instruction
		llmMessages := make([]llm.ChatMessage, 0, len(history)+2)
		llmMessages = append(llmMessages, llm.ChatMessage{
			Role:    "system",
			Content: prompt.BuildSystemPrompt(level, replyLang, scenarioSystemPrompt),
		})
		llmMessages = append(llmMessages, history...)

		if initiate {
			openingInstruction := "Start the roleplay conversation now as the character in this scenario. Greet the user warmly and ask your opening question."
			if openingPrompt != "" {
				openingInstruction = fmt.Sprintf(
					"Start the roleplay conversation now based on this opening line: %q. Keep it natural, welcoming, and provide an Indonesian translation in translation_id with empty corrections [].",
					openingPrompt,
				)
			}
			llmMessages = append(llmMessages, llm.ChatMessage{
				Role:    "user",
				Content: openingInstruction,
			})
		} else {
			llmMessages = append(llmMessages, llm.ChatMessage{
				Role:    "user",
				Content: userMessage,
			})
		}

		// 5. Panggil LLM via ChatJSON
		var aiOut llmChatOutput
		if err := s.llm.ChatJSON(ctx, llmMessages, &aiOut); err != nil {
			errCh <- fmt.Errorf("gagal memproses respons AI: %w", err)
			return
		}

		fullReply := strings.TrimSpace(aiOut.Reply)
		followUp := strings.TrimSpace(aiOut.FollowUp)
		if followUp != "" && !strings.Contains(fullReply, followUp) {
			if fullReply != "" {
				fullReply = fullReply + " " + followUp
			} else {
				fullReply = followUp
			}
		}

		// 6. Simpan message ke DB (skip simpan user message jika initiate == true)
		if !initiate {
			if _, err := s.saveMessage(ctx, conversationID, "user", userMessage, nil, ""); err != nil {
				errCh <- fmt.Errorf("gagal menyimpan pesan user: %w", err)
				return
			}
		}

		var correctionsJSON []byte
		if !initiate && len(aiOut.Corrections) > 0 {
			correctionsJSON, _ = json.Marshal(aiOut.Corrections)
		}

		if _, err := s.saveMessage(ctx, conversationID, "assistant", fullReply, correctionsJSON, aiOut.TranslationID); err != nil {
			errCh <- fmt.Errorf("gagal menyimpan balasan AI: %w", err)
			return
		}

		// Update daily progress otomatis setiap user mengirim pesan percakapan
		if !initiate && s.daily != nil {
			_ = s.daily.RecordExchange(ctx, userID)
			s.daily.RecordCorrections(ctx, userID, len(aiOut.Corrections))
			if err := addFixCards(ctx, s.db, userID, userMessage, realCorrections(userMessage, aiOut.Corrections)); err != nil {
				log.Printf("[chat] kartu ulang tidak tersimpan: %v", err)
			}
		}

		// 7. Emit SSE events
		if !initiate && len(aiOut.Corrections) > 0 {
			eventCh <- StreamEvent{
				Type: "corrections",
				Data: aiOut.Corrections,
			}
		}

		eventCh <- StreamEvent{
			Type: "reply",
			Data: map[string]any{
				"conversation_id": conversationID,
				"scenario":        scenarioID,
				"scenario_title":  scenarioTitle,
				"text":            fullReply,
				"translation_id":  aiOut.TranslationID,
			},
		}

		eventCh <- StreamEvent{
			Type: "done",
			Data: map[string]any{
				"conversation_id": conversationID,
			},
		}
	}()

	return eventCh, errCh
}

func (s *ChatService) saveMessage(ctx context.Context, conversationID int64, role, content string, corrections []byte, translation string) (int64, error) {
	var corrParam any
	if len(corrections) > 0 {
		corrParam = corrections
	}

	var transParam any
	if strings.TrimSpace(translation) != "" {
		transParam = strings.TrimSpace(translation)
	}

	var id int64
	err := s.db.QueryRow(ctx, `
        INSERT INTO messages (conversation_id, role, content, corrections, translation)
        VALUES ($1, $2, $3, $4, $5)
        RETURNING id
    `, conversationID, role, content, corrParam, transParam).Scan(&id)
	return id, err
}

func (s *ChatService) GetHistory(ctx context.Context, userID, conversationID int64) ([]HistoryMessage, error) {
	var exists bool
	err := s.db.QueryRow(ctx, `
        SELECT EXISTS(SELECT 1 FROM conversations WHERE id = $1 AND user_id = $2)
    `, conversationID, userID).Scan(&exists)
	if err != nil {
		return nil, fmt.Errorf("gagal mengecek percakapan: %w", err)
	}
	if !exists {
		return nil, ErrConversationNotFound
	}

	rows, err := s.db.Query(ctx, `
        SELECT id, conversation_id, role, content, corrections, translation, created_at
        FROM messages
        WHERE conversation_id = $1
        ORDER BY id ASC
    `, conversationID)
	if err != nil {
		return nil, fmt.Errorf("gagal mengambil riwayat pesan: %w", err)
	}
	defer rows.Close()

	messages := make([]HistoryMessage, 0)
	for rows.Next() {
		var m HistoryMessage
		var corrRaw []byte
		var transNull sql.NullString

		if err := rows.Scan(&m.ID, &m.ConversationID, &m.Role, &m.Content, &corrRaw, &transNull, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("gagal membaca baris pesan: %w", err)
		}

		if len(corrRaw) > 0 {
			_ = json.Unmarshal(corrRaw, &m.Corrections)
		}
		if transNull.Valid {
			m.Translation = transNull.String
		}
		messages = append(messages, m)
	}

	return messages, nil
}
