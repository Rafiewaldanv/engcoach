package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/username/engcoach/internal/prompt"
	"github.com/username/engcoach/internal/service/llm"
)

type PlacementQuestion struct {
	Index        int      `json:"index"`
	Section      string   `json:"section"`
	Difficulty   string   `json:"difficulty"`
	Passage      string   `json:"passage,omitempty"`
	Question     string   `json:"question"`
	Options      []string `json:"options"`
	CorrectIndex int      `json:"-"`
	Explanation  string   `json:"explanation,omitempty"`
	UserAnswer   int      `json:"user_answer"`
	IsCorrect    bool     `json:"is_correct"`
	Answered     bool     `json:"answered"`
}

type PlacementSession struct {
	ID                string              `json:"session_id"`
	UserID            int64               `json:"user_id"`
	ExamID            string              `json:"exam_id"`
	CurrentIndex      int                 `json:"current_index"`
	TotalQuestions    int                 `json:"total_questions"`
	CurrentDifficulty string              `json:"current_difficulty"`
	Streak            int                 `json:"streak"`
	Questions         []PlacementQuestion `json:"-"`
	Finished          bool                `json:"finished"`
	ResultID          int64               `json:"result_id,omitempty"`
	CreatedAt         time.Time           `json:"created_at"`
}

type PlacementResult struct {
	ID                int64              `json:"id"`
	SessionID         string             `json:"session_id"`
	UserID            int64              `json:"user_id"`
	ExamID            string             `json:"exam_id"`
	EstimatedBand     float64            `json:"estimated_band"`
	CEFRLevel         string             `json:"cefr_level"`
	WeaknessMap       map[string]float64 `json:"weakness_map"`
	Summary           string             `json:"summary"`
	RecommendedTarget float64            `json:"recommended_target"`
	RecommendedWeeks  int                `json:"recommended_weeks"`
	CorrectCount      int                `json:"correct_count"`
	TotalQuestions    int                `json:"total_questions"`
	StudyPlanID       int64              `json:"study_plan_id,omitempty"`
	CreatedAt         string             `json:"created_at"`
}

type PlacementService struct {
	db       *pgxpool.Pool
	llm      llm.Client
	planSvc  *StudyPlanService
	mu       sync.RWMutex
	sessions map[string]*PlacementSession
	results  map[int64]*PlacementResult
}

func NewPlacementService(db *pgxpool.Pool, llmClient llm.Client, planSvc *StudyPlanService) *PlacementService {
	return &PlacementService{
		db:       db,
		llm:      llmClient,
		planSvc:  planSvc,
		sessions: make(map[string]*PlacementSession),
		results:  make(map[int64]*PlacementResult),
	}
}

func randomSessionID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "plc_" + hex.EncodeToString(b)
}

func (s *PlacementService) generateQuestions(ctx context.Context, examID, section, difficulty string, count int) ([]PlacementQuestion, error) {
	var raw struct {
		Questions []struct {
			Passage      string   `json:"passage"`
			Question     string   `json:"question"`
			Options      []string `json:"options"`
			CorrectIndex int      `json:"correct_index"`
			Explanation  string   `json:"explanation"`
		} `json:"questions"`
	}

	messages := []llm.ChatMessage{
		{Role: "system", Content: "You are an official English placement exam generator. Output ONLY valid strict JSON."},
		{Role: "user", Content: prompt.GenerateQuestionsPrompt(examID, section, difficulty, count)},
	}
	if err := s.llm.ChatJSON(ctx, messages, &raw); err != nil {
		return nil, err
	}

	var out []PlacementQuestion
	for _, q := range raw.Questions {
		// Soal tanpa kunci yang sah dibuang, supaya jawaban benar tidak dinilai salah.
		if q.Question == "" || len(q.Options) != 4 || q.CorrectIndex < 0 || q.CorrectIndex > 3 || len(out) == count {
			continue
		}
		out = append(out, PlacementQuestion{
			Section:      section,
			Difficulty:   difficulty,
			Passage:      q.Passage,
			Question:     q.Question,
			Options:      q.Options,
			CorrectIndex: q.CorrectIndex,
			Explanation:  q.Explanation,
			UserAnswer:   -1,
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("tidak ada soal %s yang sah dari LLM", section)
	}
	return out, nil
}

// StartPlacement menyiapkan 20 soal: 5 per bagian. Satu panggilan AI per bagian,
// karena satu panggilan per soal melewati batas token per menit.
func (s *PlacementService) StartPlacement(ctx context.Context, userID int64, examID string) (*PlacementSession, error) {
	if examID == "" {
		examID = "ielts_academic"
	}
	if s.llm == nil {
		return nil, errors.New("LLM client belum terkonfigurasi")
	}

	const perSection = 5
	sections := []struct{ name, difficulty string }{
		{"grammar", "easy"}, {"vocabulary", "medium"}, {"reading", "medium"}, {"listening", "medium"},
	}
	parts := make([][]PlacementQuestion, len(sections))
	errs := make([]error, len(sections))
	var wg sync.WaitGroup
	for i, sec := range sections {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// AI kadang memberi kurang dari yang diminta: minta lagi kekurangannya saja.
			for try := 0; try < 3 && len(parts[i]) < perSection; try++ {
				more, err := s.generateQuestions(ctx, examID, sec.name, sec.difficulty, perSection-len(parts[i]))
				parts[i] = append(parts[i], more...)
				errs[i] = err
				var limited *llm.RateLimitError
				if errors.As(err, &limited) {
					break
				}
			}
			if len(parts[i]) == perSection {
				errs[i] = nil
			} else if errs[i] == nil {
				errs[i] = fmt.Errorf("soal %s hanya %d dari %d", sec.name, len(parts[i]), perSection)
			}
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("gagal menyiapkan soal placement test: %w", err)
	}
	questions := slices.Concat(parts...)
	for i := range questions {
		questions[i].Index = i
	}

	sess := &PlacementSession{
		ID:                randomSessionID(),
		UserID:            userID,
		ExamID:            examID,
		CurrentIndex:      0,
		TotalQuestions:    len(questions),
		CurrentDifficulty: "easy",
		Streak:            0,
		Questions:         questions,
		Finished:          false,
		CreatedAt:         time.Now(),
	}

	s.mu.Lock()
	s.sessions[sess.ID] = sess
	s.mu.Unlock()

	return sess, nil
}

func (s *PlacementService) GetSession(sessionID string) (*PlacementSession, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sess, ok := s.sessions[sessionID]
	if !ok {
		return nil, errors.New("sesi placement test tidak ditemukan atau sudah kedaluwarsa")
	}
	return sess, nil
}

// SubmitAnswer checks ownership, enforces sequential index == CurrentIndex, and adapts difficulty
func (s *PlacementService) SubmitAnswer(ctx context.Context, userID int64, sessionID string, idx int, answer int) (*PlacementSession, bool, string, error) {
	s.mu.Lock()
	sess, ok := s.sessions[sessionID]
	if !ok || sess.UserID != userID {
		s.mu.Unlock()
		return nil, false, "", errors.New("sesi placement test tidak ditemukan")
	}
	if sess.Finished {
		s.mu.Unlock()
		return nil, false, "", errors.New("sesi placement test sudah selesai")
	}
	if idx != sess.CurrentIndex || idx < 0 || idx >= len(sess.Questions) {
		s.mu.Unlock()
		return nil, false, "", errors.New("indeks soal tidak sesuai urutan aktif")
	}

	q := &sess.Questions[idx]
	q.UserAnswer = answer
	q.Answered = true
	q.IsCorrect = (answer == q.CorrectIndex)
	explanation := q.Explanation

	// Logika adaptif: 2 jawaban benar berturut-turut naikkan difficulty, salah turunkan difficulty
	if q.IsCorrect {
		if sess.Streak < 0 {
			sess.Streak = 1
		} else {
			sess.Streak++
		}
		if sess.Streak >= 2 {
			sess.CurrentDifficulty = stepDifficultyUp(q.Difficulty)
		} else {
			sess.CurrentDifficulty = q.Difficulty
		}
	} else {
		if sess.Streak > 0 {
			sess.Streak = -1
		} else {
			sess.Streak--
		}
		sess.CurrentDifficulty = stepDifficultyDown(q.Difficulty)
	}

	nextIdx := idx + 1
	sess.CurrentIndex = nextIdx
	nextDiff := sess.CurrentDifficulty
	examID := sess.ExamID
	var nextSection string
	var needAdapt bool
	if nextIdx < len(sess.Questions) {
		nextSection = sess.Questions[nextIdx].Section
		needAdapt = (sess.Questions[nextIdx].Difficulty != nextDiff)
	}
	isCorrect := q.IsCorrect
	s.mu.Unlock()

	// Regenerasi soal berikutnya secara adaptif jika target difficulty berubah
	if needAdapt && s.llm != nil {
		// Kalau AI lambat atau sibuk, soal yang sudah siap tetap dipakai.
		adaptCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		if adapted, err := s.generateQuestions(adaptCtx, examID, nextSection, nextDiff, 1); err == nil {
			adapted[0].Index = nextIdx
			s.mu.Lock()
			if curSess, exists := s.sessions[sessionID]; exists && nextIdx < len(curSess.Questions) {
				curSess.Questions[nextIdx] = adapted[0]
			}
			s.mu.Unlock()
		}
	}

	return sess, isCorrect, explanation, nil
}

// FinishPlacement computes band + weakness map, saves to placements, and triggers GeneratePlan
func (s *PlacementService) FinishPlacement(ctx context.Context, userID int64, sessionID string) (*PlacementResult, error) {
	s.mu.Lock()
	sess, ok := s.sessions[sessionID]
	if !ok || sess.UserID != userID {
		s.mu.Unlock()
		return nil, errors.New("sesi placement test tidak ditemukan")
	}
	sess.Finished = true
	questionsCopy := make([]PlacementQuestion, len(sess.Questions))
	copy(questionsCopy, sess.Questions)
	examID := sess.ExamID
	s.mu.Unlock()

	type stat struct {
		earned float64
		max    float64
	}
	skillStats := map[string]*stat{
		"grammar":    {},
		"vocabulary": {},
		"reading":    {},
		"listening":  {},
	}

	correctCount := 0
	var lines []string
	for _, q := range questionsCopy {
		w := difficultyWeight(q.Difficulty)
		st, exists := skillStats[q.Section]
		if !exists {
			st = &stat{}
			skillStats[q.Section] = st
		}
		st.max += w
		if q.IsCorrect {
			correctCount++
			st.earned += w
		}
		lines = append(lines, fmt.Sprintf("Q%d [%s | %s]: correct=%v", q.Index+1, q.Section, q.Difficulty, q.IsCorrect))
	}

	fallbackWeakness := make(map[string]float64)
	var totalEarned, totalMax float64
	for k, st := range skillStats {
		totalEarned += st.earned
		totalMax += st.max
		if st.max > 0 {
			fallbackWeakness[k] = math.Round((st.earned / st.max) * 100)
		} else {
			fallbackWeakness[k] = 50
		}
	}

	var est struct {
		EstimatedBand     float64            `json:"estimated_band"`
		CEFRLevel         string             `json:"cefr_level"`
		WeaknessMap       map[string]float64 `json:"weakness_map"`
		Summary           string             `json:"summary"`
		RecommendedTarget float64            `json:"recommended_target"`
		RecommendedWeeks  int                `json:"recommended_weeks"`
	}

	telemetry := fmt.Sprintf("Exam: %s\nCorrect: %d/%d\nWeighted Skill Scores: %v\nDetails:\n%s",
		examID, correctCount, len(questionsCopy), fallbackWeakness, strings.Join(lines, "\n"))

	if s.llm != nil {
		messages := []llm.ChatMessage{
			{Role: "system", Content: "You are an official IELTS & TOEFL diagnostic scorer. Output ONLY valid strict JSON."},
			{Role: "user", Content: prompt.EstimateBandPrompt(telemetry)},
		}
		_ = s.llm.ChatJSON(ctx, messages, &est)
	}

	if est.EstimatedBand <= 0 {
		ratio := 0.5
		if totalMax > 0 {
			ratio = totalEarned / totalMax
		}
		if strings.Contains(strings.ToLower(examID), "toefl") {
			est.EstimatedBand = math.Round(ratio * 120)
		} else {
			// Perkiraan kasar: separuh benar sekitar band 5.5, semua benar sekitar 8.5.
			rawBand := 2.5 + ratio*6.0
			est.EstimatedBand = math.Round(rawBand*2) / 2
		}
	}
	if len(est.WeaknessMap) == 0 {
		est.WeaknessMap = fallbackWeakness
	}
	if est.CEFRLevel == "" {
		est.CEFRLevel = inferCEFR(examID, est.EstimatedBand)
	}
	if est.RecommendedTarget <= est.EstimatedBand {
		if strings.Contains(strings.ToLower(examID), "toefl") {
			est.RecommendedTarget = math.Min(120, est.EstimatedBand+15)
		} else {
			est.RecommendedTarget = math.Min(9.0, est.EstimatedBand+1.0)
		}
	}
	if est.RecommendedWeeks <= 0 {
		est.RecommendedWeeks = 6
	}
	if est.Summary == "" {
		est.Summary = fmt.Sprintf("Kamu menjawab benar %d dari %d soal. Ini perkiraan kasar dari jumlah jawaban benar, karena AI penilai sedang tidak tersedia.", correctCount, len(questionsCopy))
	}

	res := &PlacementResult{
		ID:                time.Now().UnixNano(),
		SessionID:         sessionID,
		UserID:            userID,
		ExamID:            examID,
		EstimatedBand:     est.EstimatedBand,
		CEFRLevel:         est.CEFRLevel,
		WeaknessMap:       est.WeaknessMap,
		Summary:           est.Summary,
		RecommendedTarget: est.RecommendedTarget,
		RecommendedWeeks:  est.RecommendedWeeks,
		CorrectCount:      correctCount,
		TotalQuestions:    len(questionsCopy),
		CreatedAt:         time.Now().Format("02 Jan 2006 15:04"),
	}

	if s.db != nil && userID > 0 {
		weakBytes, _ := json.Marshal(res.WeaknessMap)
		ansBytes, _ := json.Marshal(questionsCopy)
		var dbID int64
		err := s.db.QueryRow(ctx, `
            INSERT INTO placements (user_id, exam_id, estimated_band, cefr_level, weakness_map, answers, summary)
            VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb, $7)
            RETURNING id
        `, userID, examID, res.EstimatedBand, res.CEFRLevel, string(weakBytes), string(ansBytes), res.Summary).Scan(&dbID)
		if err != nil {
			return nil, fmt.Errorf("gagal menyimpan hasil placement: %w", err)
		}
		res.ID = dbID

		level := "beginner"
		switch strings.ToUpper(strings.TrimSpace(res.CEFRLevel)) {
		case "B1", "B2":
			level = "intermediate"
		case "C1", "C2":
			level = "advanced"
		}
		_, _ = s.db.Exec(ctx, `UPDATE users SET level = $1 WHERE id = $2`, level, userID)
	}

	// Trigger otomatis GeneratePlan setelah placement selesai
	if s.planSvc != nil {
		if plan, err := s.planSvc.GeneratePlan(ctx, userID, examID, res.RecommendedTarget, res.RecommendedWeeks, res.WeaknessMap); err == nil && plan != nil {
			res.StudyPlanID = plan.ID
		}
	}

	s.mu.Lock()
	sess.ResultID = res.ID
	s.results[res.ID] = res
	s.mu.Unlock()

	return res, nil
}

func (s *PlacementService) GetPlacementResult(ctx context.Context, userID int64, id int64) (*PlacementResult, error) {
	s.mu.RLock()
	if res, ok := s.results[id]; ok {
		s.mu.RUnlock()
		if res.UserID != userID {
			return nil, errors.New("hasil placement test tidak ditemukan")
		}
		return res, nil
	}
	s.mu.RUnlock()

	if s.db != nil && id > 0 && userID > 0 {
		var res PlacementResult
		var weakRaw []byte
		var createdAt time.Time
		err := s.db.QueryRow(ctx, `
            SELECT id, user_id, exam_id, estimated_band, cefr_level, weakness_map, summary, created_at
            FROM placements
            WHERE id = $1 AND user_id = $2
        `, id, userID).Scan(&res.ID, &res.UserID, &res.ExamID, &res.EstimatedBand, &res.CEFRLevel, &weakRaw, &res.Summary, &createdAt)
		if err == nil {
			_ = json.Unmarshal(weakRaw, &res.WeaknessMap)
			res.CreatedAt = createdAt.Format("02 Jan 2006 15:04")
			if strings.Contains(strings.ToLower(res.ExamID), "toefl") {
				res.RecommendedTarget = math.Min(120, res.EstimatedBand+15)
			} else {
				res.RecommendedTarget = math.Min(9.0, res.EstimatedBand+1.0)
			}
			res.RecommendedWeeks = 6
			return &res, nil
		}
	}

	return nil, errors.New("hasil placement test tidak ditemukan")
}

func stepDifficultyUp(cur string) string {
	switch strings.ToLower(cur) {
	case "easy":
		return "medium"
	default:
		return "hard"
	}
}

func stepDifficultyDown(cur string) string {
	switch strings.ToLower(cur) {
	case "hard":
		return "medium"
	default:
		return "easy"
	}
}

func difficultyWeight(d string) float64 {
	switch strings.ToLower(d) {
	case "hard":
		return 1.5
	case "medium":
		return 1.0
	default:
		return 0.75
	}
}

func inferCEFR(examID string, band float64) string {
	if strings.Contains(strings.ToLower(examID), "toefl") {
		switch {
		case band >= 110:
			return "C2"
		case band >= 95:
			return "C1"
		case band >= 72:
			return "B2"
		case band >= 42:
			return "B1"
		default:
			return "A2"
		}
	}
	switch {
	case band >= 8.5:
		return "C2"
	case band >= 7.0:
		return "C1"
	case band >= 5.5:
		return "B2"
	case band >= 4.0:
		return "B1"
	default:
		return "A2"
	}
}
