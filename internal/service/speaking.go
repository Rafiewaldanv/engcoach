package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/username/engcoach/internal/model"
	"github.com/username/engcoach/internal/prompt"
	"github.com/username/engcoach/internal/service/llm"
)

type SpeakingCriteria struct {
	FluencyCoherence float64 `json:"fluency_coherence"`
	Lexical          float64 `json:"lexical"`
	Grammar          float64 `json:"grammar"`
	Pronunciation    float64 `json:"pronunciation"`
}

type SpeakingFeedback struct {
	Band               float64          `json:"band"`
	Criteria           SpeakingCriteria `json:"criteria"`
	Strengths          []string         `json:"strengths"`
	Improvements       []string         `json:"improvements"`
	SampleBetterAnswer string           `json:"sample_better_answer"`
	VocabSuggestions   []string         `json:"vocab_suggestions"`
	WPM                int              `json:"wpm"`
	FillerCount        int              `json:"filler_count"`
	DurationSec        int              `json:"duration_sec"`
	WordCount          int              `json:"word_count"`
}

type SpeakingQuestionView struct {
	ID           int64    `json:"id"`
	ExamID       string   `json:"exam_id"`
	Part         string   `json:"part"`
	PartLabel    string   `json:"part_label"`
	Title        string   `json:"title"`
	PromptText   string   `json:"prompt_text"`
	BulletPoints []string `json:"bullet_points"`
	PrepSec      int      `json:"prep_sec"`
	SpeakSec     int      `json:"speak_sec"`
}

type SpeakingService struct {
	db  *pgxpool.Pool
	llm llm.Client
}

func NewSpeakingService(db *pgxpool.Pool, llmClient llm.Client) *SpeakingService {
	return &SpeakingService{
		db:  db,
		llm: llmClient,
	}
}

var fillerRegex = regexp.MustCompile(`(?i)\b(uh+|um+|er+|ah+|hmm+|you know|i mean|sort of|kind of|basically|literally)\b`)

func AnalyzeSpeechMetrics(transcript string, durationSec int) (wordCount int, wpm int, fillerCount int) {
	cleaned := strings.TrimSpace(transcript)
	if cleaned == "" {
		return 0, 0, 0
	}
	words := strings.Fields(cleaned)
	wordCount = len(words)

	matches := fillerRegex.FindAllString(cleaned, -1)
	fillerCount = len(matches)

	if durationSec <= 0 {
		durationSec = int(math.Max(1, math.Round(float64(wordCount)/2.1)))
	}
	wpm = int(math.Round(float64(wordCount) / (float64(durationSec) / 60.0)))
	return wordCount, wpm, fillerCount
}

func (s *SpeakingService) GetSpeakingQuestionByPart(ctx context.Context, part string) (*SpeakingQuestionView, error) {
	partNorm := normalizeSpeakingPart(part)
	var q model.Question
	err := s.db.QueryRow(ctx, `
        SELECT id, exam_id, task_type, difficulty, payload
        FROM questions
        WHERE LOWER(section) = 'speaking' AND (task_type = $1 OR task_type ILIKE $2)
        ORDER BY random()
        LIMIT 1
    `, partNorm, "%"+partNorm+"%").Scan(&q.ID, &q.ExamID, &q.TaskType, &q.Difficulty, &q.Payload)
	if err != nil {
		// Fallback jika DB belum di-seed
		return defaultSpeakingCueCard(partNorm), nil
	}
	view := parseSpeakingQuestionView(q)
	return &view, nil
}

func (s *SpeakingService) GetSpeakingQuestionByID(ctx context.Context, id int64) (*SpeakingQuestionView, error) {
	if id <= 0 {
		return defaultSpeakingCueCard("part2"), nil
	}
	var q model.Question
	err := s.db.QueryRow(ctx, `
        SELECT id, exam_id, task_type, difficulty, payload
        FROM questions
        WHERE id = $1 AND LOWER(section) = 'speaking'
    `, id).Scan(&q.ID, &q.ExamID, &q.TaskType, &q.Difficulty, &q.Payload)
	if err != nil {
		return defaultSpeakingCueCard("part2"), nil
	}
	view := parseSpeakingQuestionView(q)
	return &view, nil
}

func (s *SpeakingService) ScoreSpeaking(
	ctx context.Context,
	userID int64,
	examID, part, question, transcript string,
	durationSec int,
	wpm float64,
	fillers int,
) (*SpeakingFeedback, error) {
	return s.ScoreSpeakingWithQuestion(ctx, userID, 0, examID, part, question, transcript, durationSec, wpm, fillers)
}

func (s *SpeakingService) ScoreSpeakingWithQuestion(
	ctx context.Context,
	userID, questionID int64,
	examID, part, question, transcript string,
	durationSec int,
	wpm float64,
	fillers int,
) (*SpeakingFeedback, error) {
	trimmed := strings.TrimSpace(transcript)
	if trimmed == "" {
		return nil, errors.New("transkrip kosong — silakan rekam jawaban suara terlebih dahulu")
	}

	wordCount, calcWPM, calcFillers := AnalyzeSpeechMetrics(trimmed, durationSec)
	if wordCount < 8 {
		return nil, fmt.Errorf("jawaban terlalu singkat (%d kata). Coba berbicara lebih lengkap minimal 2–3 kalimat", wordCount)
	}

	if wpm <= 0 {
		wpm = float64(calcWPM)
	}
	if fillers < 0 {
		fillers = calcFillers
	} else if fillers == 0 && calcFillers > 0 {
		fillers = calcFillers
	}
	if durationSec <= 0 {
		durationSec = int(math.Max(1, math.Round(float64(wordCount)/2.1)))
	}

	if s.llm == nil {
		return nil, errors.New("LLM client belum terkonfigurasi")
	}

	systemPrompt := "You are an official IELTS & TOEFL speaking examiner. Always respond with pure valid JSON matching the exact schema requested."
	userPrompt := prompt.BuildSpeakingScorerPrompt(examID, part, question, trimmed, durationSec, wpm, fillers)

	messages := []llm.ChatMessage{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: userPrompt},
	}

	var fb SpeakingFeedback
	if err := s.llm.ChatJSON(ctx, messages, &fb); err != nil {
		return nil, fmt.Errorf("gagal menilai speaking dengan AI: %w", err)
	}

	fb.WPM = int(math.Round(wpm))
	fb.FillerCount = fillers
	fb.DurationSec = durationSec
	fb.WordCount = wordCount

	if s.db != nil && userID > 0 {
		fbBytes, _ := json.Marshal(fb)
		isPass := fb.Band >= 6.5
		_, _ = s.db.Exec(ctx, `
            INSERT INTO attempts (user_id, question_id, section, answer, is_correct, score, feedback, duration_sec, exam_id)
            VALUES ($1, NULLIF($2, 0::bigint), 'speaking', $3, $4, $5, $6::jsonb, $7, COALESCE(NULLIF($8, ''), 'ielts_academic'))
        `, userID, questionID, trimmed, isPass, fb.Band, string(fbBytes), durationSec, examID)
	}

	return &fb, nil
}

func normalizeSpeakingPart(p string) string {
	p = strings.ToLower(strings.TrimSpace(p))
	switch p {
	case "1", "part1", "part_1":
		return "part1"
	case "3", "part3", "part_3":
		return "part3"
	default:
		return "part2"
	}
}

func parseSpeakingQuestionView(q model.Question) SpeakingQuestionView {
	var p struct {
		Title        string   `json:"title"`
		Prompt       string   `json:"prompt"`
		BulletPoints []string `json:"bullet_points"`
		PrepSec      int      `json:"prep_sec"`
		SpeakSec     int      `json:"speak_sec"`
	}
	_ = json.Unmarshal(q.Payload, &p)

	partNorm := normalizeSpeakingPart(q.TaskType)
	partLabel := "Part 2"
	prepSec, speakSec := 60, 120
	switch partNorm {
	case "part1":
		partLabel = "Part 1"
		prepSec, speakSec = 5, 45
	case "part3":
		partLabel = "Part 3"
		prepSec, speakSec = 10, 60
	}
	if p.PrepSec > 0 {
		prepSec = p.PrepSec
	}
	if p.SpeakSec > 0 {
		speakSec = p.SpeakSec
	}

	fullPrompt := p.Title
	if p.Prompt != "" && p.Prompt != p.Title {
		fullPrompt = p.Title + "\n" + p.Prompt
	}
	if len(p.BulletPoints) > 0 {
		fullPrompt += "\nYou should say:\n- " + strings.Join(p.BulletPoints, "\n- ")
	}

	return SpeakingQuestionView{
		ID:           q.ID,
		ExamID:       q.ExamID,
		Part:         partNorm,
		PartLabel:    partLabel,
		Title:        p.Title,
		PromptText:   fullPrompt,
		BulletPoints: p.BulletPoints,
		PrepSec:      prepSec,
		SpeakSec:     speakSec,
	}
}

func defaultSpeakingCueCard(partNorm string) *SpeakingQuestionView {
	switch partNorm {
	case "part1":
		return &SpeakingQuestionView{
			ID:           0,
			ExamID:       "ielts_academic",
			Part:         "part1",
			PartLabel:    "Part 1",
			Title:        "Hometown & Daily Routine",
			PromptText:   "Let's talk about where you live. What do you enjoy most about your neighborhood, and has it changed much in recent years?",
			BulletPoints: []string{"describe your neighborhood", "mention what makes it convenient or enjoyable", "explain any recent changes"},
			PrepSec:      5,
			SpeakSec:     45,
		}
	case "part3":
		return &SpeakingQuestionView{
			ID:           0,
			ExamID:       "ielts_academic",
			Part:         "part3",
			PartLabel:    "Part 3",
			Title:        "Public Spaces & Urban Lifestyle",
			PromptText:   "Why do you think quiet green spaces and cafés are important for people living in modern cities?",
			BulletPoints: []string{"impact on mental well-being", "social interaction vs solitude", "how city planners can improve public spaces"},
			PrepSec:      10,
			SpeakSec:     60,
		}
	default:
		return &SpeakingQuestionView{
			ID:         0,
			ExamID:     "ielts_academic",
			Part:       "part2",
			PartLabel:  "Part 2",
			Title:      "Describe a place you like to visit",
			PromptText: "Describe a place you like to visit\nYou should say:\n- where it is\n- how often you go\n- what you do there\n- and explain why you like it",
			BulletPoints: []string{
				"where it is",
				"how often you go",
				"what you do there",
				"and explain why you like it",
			},
			PrepSec:  60,
			SpeakSec: 120,
		}
	}
}
