package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/username/engcoach/internal/prompt"
	"github.com/username/engcoach/internal/service/llm"
)

var (
	ErrPracticeNotFound   = errors.New("latihan tidak ditemukan")
	ErrPracticeInput      = errors.New("jawaban tidak valid")
	ErrPracticeIncomplete = errors.New("latihan belum lengkap")
)

const (
	storyLength        = 6
	reviewCardsPerDay  = 8
	maxPracticeText    = 3000
	maxCorrectionWords = 6
)

// dictationSentences dan sisanya (untuk ditirukan) membagi cerita agar semua kalimat terlatih.
var dictationSentences = []int{1, 3, 5}

var practiceTopics = []string{
	"a busy morning before class or work", "ordering food that came out wrong", "getting lost in a new city",
	"a group project with a difficult teammate", "a job interview", "a phone or laptop that broke",
	"cooking something for the first time", "planning a trip with friends", "a neighbour who is too loud",
	"trying to build an exercise habit", "shopping online and returning an item", "a visit to the doctor",
	"learning a new skill from the internet", "a rainy day that changed the plan", "saving money for something important",
	"meeting an old friend again", "moving to a new room or house", "a presentation in front of many people",
	"a favourite place in my hometown", "missing a bus or train",
}

type Lesson struct {
	Title   string   `json:"title"`
	TitleID string   `json:"title_id"`
	Story   []string `json:"story"`
	Gist    struct {
		Question      string   `json:"question"`
		Options       []string `json:"options"`
		AnswerIndex   int      `json:"answer_index"`
		ExplanationID string   `json:"explanation_id"`
	} `json:"gist"`
	Vocab []struct {
		Word      string `json:"word"`
		MeaningID string `json:"meaning_id"`
		Example   string `json:"example"`
	} `json:"vocab"`
	Speak struct {
		Prompt   string   `json:"prompt"`
		PromptID string   `json:"prompt_id"`
		Starters []string `json:"starters"`
	} `json:"speak"`
	Write struct {
		Prompt   string `json:"prompt"`
		PromptID string `json:"prompt_id"`
	} `json:"write"`
}

func (l *Lesson) valid() bool {
	if len(l.Story) < storyLength || l.Title == "" || l.Speak.Prompt == "" || l.Write.Prompt == "" {
		return false
	}
	l.Story = l.Story[:storyLength]
	for _, s := range l.Story {
		if len(normWords(s)) < 3 {
			return false
		}
	}
	return len(l.Gist.Options) >= 2 && l.Gist.AnswerIndex >= 0 && l.Gist.AnswerIndex < len(l.Gist.Options)
}

type PracticeAttempt struct {
	Step   string          `json:"step"`
	Index  int             `json:"index"`
	Answer string          `json:"answer"`
	Score  int             `json:"score"`
	Detail json.RawMessage `json:"detail"`
}

type PracticeSession struct {
	ID        int64             `json:"id"`
	Level     string            `json:"level"`
	Lesson    Lesson            `json:"lesson"`
	Completed bool              `json:"completed"`
	Attempts  []PracticeAttempt `json:"attempts"`
}

type ReviewCard struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"`
	Front string `json:"front"`
	Hint  string `json:"hint"`
}

type ReviewResult struct {
	Correct  bool   `json:"correct"`
	Back     string `json:"back"`
	Note     string `json:"note"`
	NextDays int    `json:"next_days"`
}

type PracticeFeedback struct {
	PraiseID    string           `json:"praise_id"`
	Corrections []CorrectionItem `json:"corrections"`
	TipID       string           `json:"tip_id"`
	Improved    string           `json:"improved"`
}

type PracticeService struct {
	db    *pgxpool.Pool
	llm   llm.Client
	daily *DailyService
}

func NewPracticeService(db *pgxpool.Pool, llmClient llm.Client, daily *DailyService) *PracticeService {
	return &PracticeService{db: db, llm: llmClient, daily: daily}
}

// Today mengembalikan latihan terakhir hari ini (nil bila belum ada), kartu jatuh tempo, dan level.
func (s *PracticeService) Today(ctx context.Context, userID int64) (*PracticeSession, []ReviewCard, string, error) {
	var level string
	if err := s.db.QueryRow(ctx, `SELECT level FROM users WHERE id = $1`, userID).Scan(&level); err != nil {
		return nil, nil, "", fmt.Errorf("gagal memuat level: %w", err)
	}
	rows, err := s.db.Query(ctx, `
        SELECT id, kind, front, hint FROM review_cards
        WHERE user_id = $1 AND due <= CURRENT_DATE
        ORDER BY due, id LIMIT $2
    `, userID, reviewCardsPerDay)
	if err != nil {
		return nil, nil, "", fmt.Errorf("gagal memuat kartu ulang: %w", err)
	}
	cards, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ReviewCard])
	if err != nil {
		return nil, nil, "", fmt.Errorf("gagal membaca kartu ulang: %w", err)
	}

	var id int64
	err = s.db.QueryRow(ctx, `
        SELECT id FROM practice_sessions WHERE user_id = $1 AND day = CURRENT_DATE ORDER BY id DESC LIMIT 1
    `, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, cards, level, nil
	}
	if err != nil {
		return nil, nil, "", fmt.Errorf("gagal memuat latihan: %w", err)
	}
	sess, err := s.load(ctx, userID, id)
	return sess, cards, level, err
}

func (s *PracticeService) load(ctx context.Context, userID, id int64) (*PracticeSession, error) {
	sess := &PracticeSession{ID: id}
	var raw []byte
	err := s.db.QueryRow(ctx, `
        SELECT level, lesson, completed_at IS NOT NULL FROM practice_sessions WHERE id = $1 AND user_id = $2
    `, id, userID).Scan(&sess.Level, &raw, &sess.Completed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPracticeNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("gagal memuat latihan: %w", err)
	}
	if err := json.Unmarshal(raw, &sess.Lesson); err != nil {
		return nil, fmt.Errorf("isi latihan rusak: %w", err)
	}
	rows, err := s.db.Query(ctx, `
        SELECT step, idx, answer, score, detail FROM practice_attempts WHERE session_id = $1 ORDER BY id
    `, id)
	if err != nil {
		return nil, fmt.Errorf("gagal memuat jawaban: %w", err)
	}
	if sess.Attempts, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PracticeAttempt]); err != nil {
		return nil, fmt.Errorf("gagal membaca jawaban: %w", err)
	}
	return sess, nil
}

// Start membuat latihan baru dan mengingat level pilihan pengguna.
func (s *PracticeService) Start(ctx context.Context, userID int64, level, topic string) (*PracticeSession, error) {
	switch level {
	case "beginner", "intermediate", "advanced":
	default:
		return nil, fmt.Errorf("%w: level tidak dikenal", ErrPracticeInput)
	}
	topic = strings.TrimSpace(topic)
	if len([]rune(topic)) > 80 {
		return nil, fmt.Errorf("%w: topik maksimal 80 huruf", ErrPracticeInput)
	}
	if topic == "" {
		topic = practiceTopics[rand.IntN(len(practiceTopics))]
	}

	rows, err := s.db.Query(ctx, `
        SELECT lesson->>'title' FROM practice_sessions WHERE user_id = $1 ORDER BY id DESC LIMIT 10
    `, userID)
	if err != nil {
		return nil, fmt.Errorf("gagal memuat riwayat latihan: %w", err)
	}
	recent, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("gagal membaca riwayat latihan: %w", err)
	}

	msgs := []llm.ChatMessage{
		{Role: "system", Content: "You write short, natural English lessons. Return STRICT JSON only."},
		{Role: "user", Content: prompt.BuildLessonPrompt(level, topic, recent)},
	}
	var lesson Lesson
	for try := 0; ; try++ {
		lesson = Lesson{}
		if err := s.llm.ChatJSON(ctx, msgs, &lesson); err != nil {
			return nil, fmt.Errorf("gagal membuat latihan: %w", err)
		}
		if lesson.valid() {
			break
		}
		if try == 1 {
			return nil, errors.New("gagal membuat latihan: materi dari AI tidak lengkap")
		}
	}

	raw, err := json.Marshal(lesson)
	if err != nil {
		return nil, fmt.Errorf("gagal menyimpan latihan: %w", err)
	}
	sess := &PracticeSession{Level: level, Lesson: lesson, Attempts: []PracticeAttempt{}}
	err = s.db.QueryRow(ctx, `
        WITH lvl AS (UPDATE users SET level = $2 WHERE id = $1)
        INSERT INTO practice_sessions (user_id, level, lesson) VALUES ($1, $2, $3) RETURNING id
    `, userID, level, raw).Scan(&sess.ID)
	if err != nil {
		return nil, fmt.Errorf("gagal menyimpan latihan: %w", err)
	}
	return sess, nil
}

// Check menilai jawaban yang punya kunci: inti cerita, dikte, dan menirukan.
func (s *PracticeService) Check(ctx context.Context, userID, sessionID int64, step string, idx int, answer string) (*PracticeAttempt, error) {
	sess, err := s.load(ctx, userID, sessionID)
	if err != nil {
		return nil, err
	}
	if len(answer) > maxPracticeText {
		return nil, fmt.Errorf("%w: teks terlalu panjang", ErrPracticeInput)
	}
	a := PracticeAttempt{Step: step, Index: idx, Answer: strings.TrimSpace(answer)}
	switch step {
	case "gist":
		if idx < 0 || idx >= len(sess.Lesson.Gist.Options) {
			return nil, fmt.Errorf("%w: pilihan tidak dikenal", ErrPracticeInput)
		}
		a.Answer = sess.Lesson.Gist.Options[idx]
		if idx == sess.Lesson.Gist.AnswerIndex {
			a.Score = 100
		}
		a.Detail = json.RawMessage(`{}`)
	case "dictation", "shadow":
		if idx < 0 || idx >= len(sess.Lesson.Story) {
			return nil, fmt.Errorf("%w: kalimat tidak dikenal", ErrPracticeInput)
		}
		if a.Answer == "" {
			return nil, fmt.Errorf("%w: jawaban masih kosong", ErrPracticeInput)
		}
		words, score := CompareWords(sess.Lesson.Story[idx], a.Answer)
		a.Score = score
		if a.Detail, err = json.Marshal(map[string]any{"words": words}); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("%w: langkah tidak dikenal", ErrPracticeInput)
	}
	return &a, s.saveAttempt(ctx, sessionID, a)
}

// Feedback mengoreksi bicara atau tulisan bebas dan menjadikan kesalahannya kartu ulang.
func (s *PracticeService) Feedback(ctx context.Context, userID, sessionID int64, step, text string, durationSec int) (*PracticeAttempt, error) {
	sess, err := s.load(ctx, userID, sessionID)
	if err != nil {
		return nil, err
	}
	question := sess.Lesson.Write.Prompt
	switch step {
	case "write":
	case "speak":
		question = sess.Lesson.Speak.Prompt
	default:
		return nil, fmt.Errorf("%w: langkah tidak dikenal", ErrPracticeInput)
	}
	text = strings.TrimSpace(text)
	words := len(strings.Fields(text))
	if words < 5 {
		return nil, fmt.Errorf("%w: minimal 5 kata", ErrPracticeInput)
	}
	if len(text) > maxPracticeText {
		return nil, fmt.Errorf("%w: teks terlalu panjang", ErrPracticeInput)
	}

	var fb PracticeFeedback
	if err := s.llm.ChatJSON(ctx, []llm.ChatMessage{
		{Role: "system", Content: "You are a precise, kind English teacher for Indonesian learners. Return STRICT JSON only."},
		{Role: "user", Content: prompt.BuildPracticeFeedbackPrompt(step, sess.Level, question, text)},
	}, &fb); err != nil {
		return nil, fmt.Errorf("gagal menilai jawaban: %w", err)
	}
	fb.Corrections = realCorrections(text, fb.Corrections)

	a := PracticeAttempt{Step: step, Answer: text, Score: len(fb.Corrections)}
	if step == "speak" {
		a.Score = 0
		if durationSec >= 3 && durationSec <= 120 {
			a.Score = words * 60 / durationSec
		}
	}
	if a.Detail, err = json.Marshal(fb); err != nil {
		return nil, err
	}
	if err := s.saveAttempt(ctx, sessionID, a); err != nil {
		return nil, err
	}
	if err := addFixCards(ctx, s.db, userID, text, fb.Corrections); err != nil {
		return nil, err
	}
	s.daily.RecordCorrections(ctx, userID, len(fb.Corrections))
	return &a, nil
}

func (s *PracticeService) saveAttempt(ctx context.Context, sessionID int64, a PracticeAttempt) error {
	if _, err := s.db.Exec(ctx, `
        INSERT INTO practice_attempts (session_id, step, idx, answer, score, detail) VALUES ($1, $2, $3, $4, $5, $6)
    `, sessionID, a.Step, a.Index, a.Answer, a.Score, a.Detail); err != nil {
		return fmt.Errorf("gagal menyimpan jawaban: %w", err)
	}
	return nil
}

// Complete menutup latihan bila dengar, bicara, dan tulis semuanya dikerjakan, lalu menaikkan streak.
func (s *PracticeService) Complete(ctx context.Context, userID, sessionID int64) (int, error) {
	sess, err := s.load(ctx, userID, sessionID)
	if err != nil {
		return 0, err
	}
	if missing := missingSteps(sess.Attempts); len(missing) > 0 {
		return 0, fmt.Errorf("%w: kerjakan %s dulu", ErrPracticeIncomplete, strings.Join(missing, ", "))
	}
	for _, v := range sess.Lesson.Vocab {
		if v.Word == "" || v.MeaningID == "" {
			continue
		}
		if err := addVocabCard(ctx, s.db, userID, v.MeaningID, v.Word, v.Example); err != nil {
			return 0, err
		}
	}
	if _, err := s.db.Exec(ctx, `
        UPDATE practice_sessions SET completed_at = NOW() WHERE id = $1 AND completed_at IS NULL
    `, sessionID); err != nil {
		return 0, fmt.Errorf("gagal menutup latihan: %w", err)
	}
	return s.daily.UpdateStreak(ctx, userID)
}

func missingSteps(attempts []PracticeAttempt) []string {
	done := map[string]bool{}
	for _, a := range attempts {
		done[a.Step] = true
		if a.Step == "dictation" {
			done[fmt.Sprint("dictation", a.Index)] = true
		}
	}
	var missing []string
	for _, i := range dictationSentences {
		if !done[fmt.Sprint("dictation", i)] {
			missing = append(missing, "dikte")
			break
		}
	}
	if !done["speak"] {
		missing = append(missing, "bicara")
	}
	if !done["write"] {
		missing = append(missing, "tulis")
	}
	return missing
}

func (s *PracticeService) Transcribe(ctx context.Context, filename string, audio []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	return s.llm.Transcribe(ctx, filename, strings.NewReader(string(audio)))
}

// Jeda ulang dalam hari; indeksnya adalah berapa kali berturut-turut benar.
var reviewIntervals = []int{1, 3, 7, 16, 35}

func nextReview(step int, correct bool) (int, int) {
	if !correct {
		return 0, reviewIntervals[0]
	}
	step = min(step+1, len(reviewIntervals)-1)
	return step, reviewIntervals[step]
}

func (s *PracticeService) Review(ctx context.Context, userID, cardID int64, answer string) (*ReviewResult, error) {
	var front, hint, back string
	var step int
	res := &ReviewResult{}
	err := s.db.QueryRow(ctx, `
        SELECT front, hint, back, note, step FROM review_cards WHERE id = $1 AND user_id = $2
    `, cardID, userID).Scan(&front, &hint, &back, &res.Note, &step)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPracticeNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("gagal memuat kartu: %w", err)
	}
	res.Back = back
	// Kalimat utuh yang sudah diperbaiki juga diterima.
	res.Correct = sameText(answer, back) || (hint != "" && sameText(answer, strings.Replace(front, hint, back, 1)))

	step, res.NextDays = nextReview(step, res.Correct)
	// Syarat due mencegah klik ganda memajukan jadwal dua kali.
	if _, err := s.db.Exec(ctx, `
        UPDATE review_cards SET step = $3, due = CURRENT_DATE + $4::int
        WHERE id = $1 AND user_id = $2 AND due <= CURRENT_DATE
    `, cardID, userID, step, res.NextDays); err != nil {
		return nil, fmt.Errorf("gagal menyimpan kartu: %w", err)
	}
	return res, nil
}

type dbExecer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func addVocabCard(ctx context.Context, db dbExecer, userID int64, meaning, word, example string) error {
	if _, err := db.Exec(ctx, `
        INSERT INTO review_cards (user_id, kind, front, back, note) VALUES ($1, 'vocab', $2, $3, $4)
        ON CONFLICT DO NOTHING
    `, userID, meaning, word, example); err != nil {
		return fmt.Errorf("gagal menyimpan kartu kosakata: %w", err)
	}
	return nil
}

// addFixCards menyimpan kesalahan pendek beserta kalimat asalnya; koreksi panjang tidak bisa diuji ulang dengan adil.
func addFixCards(ctx context.Context, db dbExecer, userID int64, text string, items []CorrectionItem) error {
	for _, it := range items {
		if len(strings.Fields(it.Correct)) > maxCorrectionWords {
			continue
		}
		if _, err := db.Exec(ctx, `
            INSERT INTO review_cards (user_id, kind, front, hint, back, note) VALUES ($1, 'fix', $2, $3, $4, $5)
            ON CONFLICT DO NOTHING
        `, userID, sentenceWith(text, it.Wrong), it.Wrong, it.Correct, it.ExplID); err != nil {
			return fmt.Errorf("gagal menyimpan kartu koreksi: %w", err)
		}
	}
	return nil
}
