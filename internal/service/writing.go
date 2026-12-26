package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/username/engcoach/internal/model"
	"github.com/username/engcoach/internal/prompt"
	"github.com/username/engcoach/internal/service/llm"
)

type WritingCriteria struct {
	TaskAchievement float64 `json:"task_achievement"`
	Coherence       float64 `json:"coherence"`
	Lexical         float64 `json:"lexical"`
	Grammar         float64 `json:"grammar"`
}

type WritingImprovement struct {
	Issue   string `json:"issue"`
	Fix     string `json:"fix"`
	Snippet string `json:"snippet"`
}

type VocabUpgrade struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type WritingFeedback struct {
	Band             float64              `json:"band"`
	Criteria         WritingCriteria      `json:"criteria"`
	Strengths        []string             `json:"strengths"`
	Improvements     []WritingImprovement `json:"improvements"`
	CorrectedSnippet string               `json:"corrected_snippet"`
	VocabUpgrades    []VocabUpgrade       `json:"vocab_upgrades"`
	WordCount        int                  `json:"word_count"`
}

type WritingQuestionView struct {
	ID           int64  `json:"id"`
	ExamID       string `json:"exam_id"`
	ExamLabel    string `json:"exam_label"`
	TaskType     string `json:"task_type"`
	TaskLabel    string `json:"task_label"`
	Difficulty   string `json:"difficulty"`
	Title        string `json:"title"`
	PromptText   string `json:"prompt_text"`
	MinWords     int    `json:"min_words"`
	TimeLimitSec int    `json:"time_limit_sec"`
}

type WritingAttemptHistory struct {
	ID        int64           `json:"id"`
	Score     float64         `json:"score"`
	Answer    string          `json:"answer"`
	Feedback  WritingFeedback `json:"feedback"`
	CreatedAt string          `json:"created_at"`
}

type WritingService struct {
	db  *pgxpool.Pool
	llm llm.Client
}

func NewWritingService(db *pgxpool.Pool, llmClient llm.Client) *WritingService {
	return &WritingService{
		db:  db,
		llm: llmClient,
	}
}

func CountWords(text string) int {
	return len(strings.Fields(strings.TrimSpace(text)))
}

func (s *WritingService) ListWritingQuestions(ctx context.Context) ([]WritingQuestionView, error) {
	query := `
        SELECT id, exam_id, task_type, difficulty, payload
        FROM questions
        WHERE LOWER(section) = 'writing'
        ORDER BY id ASC
    `
	rows, err := s.db.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query writing questions: %w", err)
	}
	defer rows.Close()

	var list []WritingQuestionView
	for rows.Next() {
		var q model.Question
		if err := rows.Scan(&q.ID, &q.ExamID, &q.TaskType, &q.Difficulty, &q.Payload); err != nil {
			return nil, fmt.Errorf("scan writing question: %w", err)
		}
		list = append(list, parseWritingQuestionView(q))
	}
	return list, rows.Err()
}

func (s *WritingService) GetWritingQuestion(ctx context.Context, id int64) (*WritingQuestionView, error) {
	var q model.Question
	err := s.db.QueryRow(ctx, `
        SELECT id, exam_id, task_type, difficulty, payload
        FROM questions
        WHERE id = $1 AND LOWER(section) = 'writing'
    `, id).Scan(&q.ID, &q.ExamID, &q.TaskType, &q.Difficulty, &q.Payload)
	if err != nil {
		return nil, err
	}
	view := parseWritingQuestionView(q)
	return &view, nil
}

func (s *WritingService) ListUserAttempts(ctx context.Context, userID, questionID int64) ([]WritingAttemptHistory, error) {
	rows, err := s.db.Query(ctx, `
        SELECT id, score, answer, feedback, to_char(created_at, 'DD Mon YYYY HH24:MI')
        FROM attempts
        WHERE user_id = $1 AND question_id = $2 AND LOWER(section) = 'writing'
        ORDER BY created_at DESC
        LIMIT 10
    `, userID, questionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var history []WritingAttemptHistory
	for rows.Next() {
		var item WritingAttemptHistory
		var rawFB []byte
		if err := rows.Scan(&item.ID, &item.Score, &item.Answer, &rawFB, &item.CreatedAt); err != nil {
			continue
		}
		_ = json.Unmarshal(rawFB, &item.Feedback)
		history = append(history, item)
	}
	return history, nil
}

func (s *WritingService) ScoreEssay(ctx context.Context, userID int64, examID, taskType, questionPrompt, essay string) (*WritingFeedback, error) {
	return s.ScoreEssayWithQuestion(ctx, userID, 0, examID, taskType, questionPrompt, essay, 0)
}

func (s *WritingService) ScoreEssayWithQuestion(
	ctx context.Context,
	userID, questionID int64,
	examID, taskType, questionPrompt, essay string,
	durationSec int,
) (*WritingFeedback, error) {
	words := CountWords(essay)
	examLower := strings.ToLower(strings.TrimSpace(examID))
	taskLower := strings.ToLower(strings.TrimSpace(taskType))

	if strings.Contains(examLower, "toefl") || strings.Contains(taskLower, "toefl") {
		minWords := 150
		if strings.Contains(taskLower, "discussion") {
			minWords = 100
		}
		if words < minWords {
			return nil, fmt.Errorf("jumlah kata terlalu pendek (%d kata). Minimum untuk %s adalah %d kata", words, taskType, minWords)
		}
	} else {
		if strings.Contains(taskLower, "task1") || strings.Contains(taskLower, "task_1") || strings.Contains(taskLower, "t1") || strings.Contains(taskLower, "chart") {
			if words < 150 {
				return nil, fmt.Errorf("jumlah kata terlalu pendek (%d kata). Minimum IELTS Task 1 adalah 150 kata", words)
			}
		} else {
			if words < 250 {
				return nil, fmt.Errorf("jumlah kata terlalu pendek (%d kata). Minimum IELTS Task 2 adalah 250 kata", words)
			}
		}
	}

	if s.llm == nil {
		return nil, errors.New("LLM client belum terkonfigurasi")
	}

	systemPrompt := "You are an official IELTS & TOEFL writing examiner. Always output pure valid JSON matching the exact schema requested."
	userPrompt := prompt.BuildWritingScorerPrompt(examID, taskType, questionPrompt, essay)

	messages := []llm.ChatMessage{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: userPrompt},
	}

	var fb WritingFeedback
	if err := s.llm.ChatJSON(ctx, messages, &fb); err != nil {
		return nil, fmt.Errorf("gagal menilai essay dengan AI: %w", err)
	}
	fb.WordCount = words

	if s.db != nil && userID > 0 {
		fbBytes, _ := json.Marshal(fb)
		isPass := fb.Band >= 6.5
		if strings.Contains(examLower, "toefl") {
			isPass = fb.Band >= 3.5
		}
		_, _ = s.db.Exec(ctx, `
            INSERT INTO attempts (user_id, question_id, section, answer, is_correct, score, feedback, duration_sec, exam_id)
            VALUES ($1, NULLIF($2, 0::bigint), 'writing', $3, $4, $5, $6::jsonb, $7, COALESCE(NULLIF($8, ''), 'ielts_academic'))
        `, userID, questionID, essay, isPass, fb.Band, string(fbBytes), durationSec, examID)
	}

	return &fb, nil
}

func parseWritingQuestionView(q model.Question) WritingQuestionView {
	var p struct {
		Title        string `json:"title"`
		Prompt       string `json:"prompt"`
		MinWords     int    `json:"min_words"`
		TimeLimitSec int    `json:"time_limit_sec"`
	}
	_ = json.Unmarshal(q.Payload, &p)

	examLabel := "IELTS Academic"
	if strings.Contains(strings.ToLower(q.ExamID), "toefl") {
		examLabel = "TOEFL iBT"
	}

	taskLower := strings.ToLower(q.TaskType)
	taskLabel := "Task 2 · Essay"
	defaultMin := 250
	defaultTime := 2400

	switch {
	case strings.Contains(taskLower, "task1") || strings.Contains(taskLower, "task_1") || strings.Contains(taskLower, "chart"):
		taskLabel = "Task 1 · Academic Report"
		defaultMin = 150
		defaultTime = 1200
	case strings.Contains(taskLower, "integrated"):
		taskLabel = "Integrated Writing"
		defaultMin = 150
		defaultTime = 1200
	case strings.Contains(taskLower, "discussion"):
		taskLabel = "Academic Discussion"
		defaultMin = 100
		defaultTime = 600
	}

	if p.MinWords > 0 {
		defaultMin = p.MinWords
	}
	if p.TimeLimitSec > 0 {
		defaultTime = p.TimeLimitSec
	}
	if defaultMin <= 160 && examLabel != "TOEFL iBT" {
		taskLabel = "Task 1 · Report"
		if p.TimeLimitSec <= 0 {
			defaultTime = 1200
		}
	}
	if p.Title == "" {
		p.Title = examLabel + " — " + taskLabel
	}

	return WritingQuestionView{
		ID:           q.ID,
		ExamID:       q.ExamID,
		ExamLabel:    examLabel,
		TaskType:     q.TaskType,
		TaskLabel:    taskLabel,
		Difficulty:   q.Difficulty,
		Title:        p.Title,
		PromptText:   p.Prompt,
		MinWords:     defaultMin,
		TimeLimitSec: defaultTime,
	}
}
