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
		payloadBytes, err := json.Marshal(plan)
		if err != nil {
			return nil, fmt.Errorf("gagal serialisasi study plan: %w", err)
		}
		if err := s.db.QueryRow(ctx, `
            INSERT INTO study_plans (user_id, exam_id, target_band, weeks_count, plan_payload)
            VALUES ($1, $2, $3, $4, $5::jsonb)
            RETURNING id
        `, userID, examID, targetBand, weeks, string(payloadBytes)).Scan(&plan.ID); err != nil {
			return nil, fmt.Errorf("gagal menyimpan study plan: %w", err)
		}
	}

	return plan, nil
}

func (s *StudyPlanService) GetLatestPlan(ctx context.Context, userID int64) (*StudyPlan, error) {
	if s.db == nil || userID <= 0 {
		return nil, errors.New("study plan belum tersedia")
	}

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

func (s *StudyPlanService) ToggleDayTask(ctx context.Context, userID, planID int64, weekNum, dayNum int) (bool, error) {
	if s.db == nil || userID <= 0 || planID <= 0 {
		return false, errors.New("study plan tidak valid")
	}

	var raw []byte
	err := s.db.QueryRow(ctx, `
        SELECT plan_payload
        FROM study_plans
        WHERE id = $1 AND user_id = $2
    `, planID, userID).Scan(&raw)
	if err != nil {
		return false, errors.New("study plan tidak ditemukan")
	}

	var plan StudyPlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		return false, fmt.Errorf("gagal membaca payload study plan: %w", err)
	}

	found := false
	newState := false
	for wi := range plan.Weeks {
		if plan.Weeks[wi].Week != weekNum {
			continue
		}
		for di := range plan.Weeks[wi].Days {
			if plan.Weeks[wi].Days[di].Day == dayNum {
				plan.Weeks[wi].Days[di].Completed = !plan.Weeks[wi].Days[di].Completed
				newState = plan.Weeks[wi].Days[di].Completed
				found = true
				break
			}
		}
	}
	if !found {
		return false, errors.New("hari tugas tidak ditemukan pada study plan")
	}

	updatedBytes, err := json.Marshal(&plan)
	if err != nil {
		return false, err
	}

	if _, err := s.db.Exec(ctx, `
        UPDATE study_plans
        SET plan_payload = $1::jsonb, plan_json = $1::jsonb
        WHERE id = $2 AND user_id = $3
    `, string(updatedBytes), planID, userID); err != nil {
		return false, fmt.Errorf("gagal menyimpan progres study plan: %w", err)
	}

	return newState, nil
}
