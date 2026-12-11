package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/username/engcoach/internal/prompt"
	"github.com/username/engcoach/internal/service/llm"
)

type StudyDayTask struct {
	Day         int      `json:"day"`
	Title       string   `json:"title"`
	Skill       string   `json:"skill"`
	DurationMin int      `json:"duration_min"`
	ActionURL   string   `json:"action_url"`
	Tasks       []string `json:"tasks"`
	Completed   bool     `json:"completed"`
}

type StudyWeek struct {
	Week  int            `json:"week"`
	Theme string         `json:"theme"`
	Days  []StudyDayTask `json:"days"`
}

type StudyPlan struct {
	ID           int64              `json:"id"`
	UserID       int64              `json:"user_id"`
	ExamID       string             `json:"exam_id"`
	TargetBand   float64            `json:"target_band"`
	WeeksCount   int                `json:"weeks_count"`
	Title        string             `json:"title"`
	FocusSummary string             `json:"focus_summary"`
	WeaknessMap  map[string]float64 `json:"weakness_map"`
	Weeks        []StudyWeek        `json:"weeks"`
	CreatedAt    string             `json:"created_at"`
}

type StudyPlanService struct {
	db  *pgxpool.Pool
	llm llm.Client
}

func NewStudyPlanService(db *pgxpool.Pool, llmClient llm.Client) *StudyPlanService {
	return &StudyPlanService{
		db:  db,
		llm: llmClient,
	}
}

func (s *StudyPlanService) EnsureTables(ctx context.Context) {
	if s.db == nil {
		return
	}
	_, _ = s.db.Exec(ctx, `
        CREATE TABLE IF NOT EXISTS placements (
            id BIGSERIAL PRIMARY KEY,
            user_id BIGINT NOT NULL,
            exam_id TEXT NOT NULL,
            estimated_band NUMERIC(4,1) NOT NULL,
            cefr_level TEXT NOT NULL DEFAULT 'B2',
            weakness_map JSONB NOT NULL DEFAULT '{}'::jsonb,
            answers JSONB NOT NULL DEFAULT '[]'::jsonb,
            summary TEXT NOT NULL DEFAULT '',
            created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
        );
        CREATE TABLE IF NOT EXISTS study_plans (
            id BIGSERIAL PRIMARY KEY,
            user_id BIGINT NOT NULL,
            exam_id TEXT NOT NULL,
            target_band NUMERIC(4,1) NOT NULL,
            weeks_count INT NOT NULL,
            plan_payload JSONB NOT NULL,
            created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
        );
    `)
}

func (s *StudyPlanService) GeneratePlan(
	ctx context.Context,
	userID int64,
	examID string,
	targetBand float64,
	weeks int,
	weaknessMap map[string]float64,
) (*StudyPlan, error) {
	if examID == "" {
		examID = "ielts_academic"
	}
	if targetBand <= 0 {
		if strings.Contains(strings.ToLower(examID), "toefl") {
			targetBand = 100
		} else {
			targetBand = 7.5
		}
	}
	if weeks <= 0 {
		weeks = 4
	}
	if weeks > 12 {
		weeks = 12
	}

	s.EnsureTables(ctx)

	weakBytes, _ := json.Marshal(weaknessMap)
	userPrompt := prompt.GenerateStudyPlanPrompt(examID, targetBand, weeks, string(weakBytes))
	systemPrompt := "You are an official IELTS & TOEFL study plan architect. Return ONLY valid strict JSON."

	var generated struct {
		Title        string      `json:"title"`
		FocusSummary string      `json:"focus_summary"`
		Weeks        []StudyWeek `json:"weeks"`
	}

	if s.llm == nil {
		return nil, errors.New("LLM client belum terkonfigurasi")
	}

	messages := []llm.ChatMessage{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: userPrompt},
	}

	if err := s.llm.ChatJSON(ctx, messages, &generated); err != nil {
		return nil, fmt.Errorf("gagal generate study plan: %w", err)
	}

	if generated.Title == "" {
		generated.Title = fmt.Sprintf("%d-Week Personalized Study Plan", weeks)
	}

	plan := &StudyPlan{
		UserID:       userID,
		ExamID:       examID,
		TargetBand:   targetBand,
		WeeksCount:   weeks,
		Title:        generated.Title,
		FocusSummary: generated.FocusSummary,
		WeaknessMap:  weaknessMap,
		Weeks:        generated.Weeks,
		CreatedAt:    time.Now().Format("02 Jan 2006"),
	}

	if s.db != nil && userID > 0 {
		payloadBytes, _ := json.Marshal(plan)
		_ = s.db.QueryRow(ctx, `
            INSERT INTO study_plans (user_id, exam_id, target_band, weeks_count, plan_payload)
            VALUES ($1, $2, $3, $4, $5::jsonb)
            RETURNING id
        `, userID, examID, targetBand, weeks, string(payloadBytes)).Scan(&plan.ID)
	}

	return plan, nil
}

func (s *StudyPlanService) GetLatestPlan(ctx context.Context, userID int64) (*StudyPlan, error) {
	if s.db == nil || userID <= 0 {
		return nil, errors.New("study plan belum tersedia")
	}
	s.EnsureTables(ctx)

	var id int64
	var raw []byte
	var createdAt time.Time
	err := s.db.QueryRow(ctx, `
        SELECT id, plan_payload, created_at
        FROM study_plans
        WHERE user_id = $1
        ORDER BY created_at DESC
        LIMIT 1
    `, userID).Scan(&id, &raw, &createdAt)
	if err != nil {
		return nil, err
	}

	var plan StudyPlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		return nil, err
	}
	plan.ID = id
	plan.CreatedAt = createdAt.Format("02 Jan 2006")
	return &plan, nil
}
