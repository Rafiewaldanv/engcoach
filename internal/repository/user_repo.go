package repository

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/username/engcoach/internal/model"
)

var (
	ErrUserNotFound      = errors.New("user tidak ditemukan")
	ErrEmailAlreadyInUse = errors.New("email sudah terdaftar")
)

func CreateUser(ctx context.Context, db *pgxpool.Pool, email, passwordHash string) (*model.User, error) {
	query := `
        INSERT INTO users (email, password_hash)
        VALUES ($1, $2)
        RETURNING id, email, password_hash, level, reply_lang, voice_enabled, created_at
    `

	var u model.User
	err := db.QueryRow(ctx, query, email, passwordHash).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.Level, &u.ReplyLang, &u.VoiceEnabled, &u.CreatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrEmailAlreadyInUse
		}
		return nil, fmt.Errorf("gagal membuat user: %w", err)
	}

	return &u, nil
}

func FindUserByEmail(ctx context.Context, db *pgxpool.Pool, email string) (*model.User, error) {
	query := `
        SELECT id, email, password_hash, level, reply_lang, voice_enabled, created_at
        FROM users
        WHERE email = $1
    `

	var u model.User
	err := db.QueryRow(ctx, query, email).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.Level, &u.ReplyLang, &u.VoiceEnabled, &u.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("gagal mencari user berdasarkan email: %w", err)
	}

	return &u, nil
}

func FindUserByID(ctx context.Context, db *pgxpool.Pool, id int64) (*model.User, error) {
	query := `
        SELECT id, email, password_hash, level, reply_lang, voice_enabled, created_at
        FROM users
        WHERE id = $1
    `

	var u model.User
	err := db.QueryRow(ctx, query, id).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.Level, &u.ReplyLang, &u.VoiceEnabled, &u.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("gagal mencari user berdasarkan ID: %w", err)
	}

	return &u, nil
}

type UserRepository struct {
	db *pgxpool.Pool
}

func NewUserRepository(db *pgxpool.Pool) *UserRepository {
	return &UserRepository{db: db}
}

type UserFullProfile struct {
	ID                   int64  `json:"id"`
	Name                 string `json:"name"`
	Email                string `json:"email"`
	Age                  int    `json:"age"`
	EducationLevel       string `json:"education_level"`
	SchoolName           string `json:"school_name"`
	AvatarURL            string `json:"avatar_url"`
	Level                string `json:"level"`
	ReplyLang            string `json:"reply_lang"`
	VoiceEnabled         bool   `json:"voice_enabled"`
	DailyReminderEnabled bool   `json:"daily_reminder_enabled"`
	DarkModeEnabled      bool   `json:"dark_mode_enabled"`
}

type UserSettingsUpdate struct {
	ReplyLang            string `json:"reply_lang"`
	VoiceEnabled         bool   `json:"voice_enabled"`
	DailyReminderEnabled bool   `json:"daily_reminder_enabled"`
	DarkModeEnabled      bool   `json:"dark_mode_enabled"`
}

type UserProfileDetailsUpdate struct {
	Name           string `json:"name"`
	Age            int    `json:"age"`
	EducationLevel string `json:"education_level"`
	SchoolName     string `json:"school_name"`
	AvatarURL      string `json:"avatar_url"`
}

func (r *UserRepository) GetUserFullProfile(ctx context.Context, userID int64) (*UserFullProfile, error) {
	r.EnsureUserProfileColumns(ctx)
	var p UserFullProfile
	p.ID = userID
	p.EducationLevel = "Kuliah"
	p.Level = "Intermediate · B2"
	p.ReplyLang = "mix"
	p.VoiceEnabled = true
	p.DailyReminderEnabled = true
	p.DarkModeEnabled = false

	if r.db == nil {
		p.Name = "EngCoach Learner"
		p.Email = "learner@engcoach.app"
		return &p, nil
	}

	err := r.db.QueryRow(ctx, `
        SELECT
            COALESCE(NULLIF(name, ''), split_part(email, '@', 1)),
            email,
            COALESCE(age, 0),
            COALESCE(NULLIF(education_level, ''), 'Kuliah'),
            COALESCE(school_name, ''),
            COALESCE(avatar_url, ''),
            COALESCE(NULLIF(level, ''), 'Intermediate · B2'),
            COALESCE(NULLIF(reply_lang, ''), 'mix'),
            COALESCE(voice_enabled, true),
            COALESCE(daily_reminder_enabled, true),
            COALESCE(dark_mode_enabled, false)
        FROM users
        WHERE id = $1
    `, userID).Scan(
		&p.Name,
		&p.Email,
		&p.Age,
		&p.EducationLevel,
		&p.SchoolName,
		&p.AvatarURL,
		&p.Level,
		&p.ReplyLang,
		&p.VoiceEnabled,
		&p.DailyReminderEnabled,
		&p.DarkModeEnabled,
	)
	if err != nil {
		_ = r.db.QueryRow(ctx, `SELECT email FROM users WHERE id = $1`, userID).Scan(&p.Email)
		if p.Email != "" {
			p.Name = strings.Split(p.Email, "@")[0]
		} else {
			p.Name = "EngCoach Learner"
		}
	}
	return &p, nil
}

func (r *UserRepository) UpdateUserProfileDetails(ctx context.Context, userID int64, upd UserProfileDetailsUpdate) error {
	r.EnsureUserProfileColumns(ctx)
	if r.db == nil || userID <= 0 {
		return nil
	}

	edu := strings.TrimSpace(upd.EducationLevel)
	switch edu {
	case "SD", "SMP", "SMA", "Kuliah":
	default:
		edu = "Kuliah"
	}

	if upd.Age < 0 {
		upd.Age = 0
	}

	if strings.TrimSpace(upd.AvatarURL) != "" {
		_, err := r.db.Exec(ctx, `
            UPDATE users
            SET name = $1,
                age = $2,
                education_level = $3,
                school_name = $4,
                avatar_url = $5
            WHERE id = $6
        `, strings.TrimSpace(upd.Name), upd.Age, edu, strings.TrimSpace(upd.SchoolName), strings.TrimSpace(upd.AvatarURL), userID)
		return err
	}

	_, err := r.db.Exec(ctx, `
        UPDATE users
        SET name = $1,
            age = $2,
            education_level = $3,
            school_name = $4
        WHERE id = $5
    `, strings.TrimSpace(upd.Name), upd.Age, edu, strings.TrimSpace(upd.SchoolName), userID)
	return err
}

func normalizeReplyLang(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "mix", "bilingual":
		return "mix", nil
	case "en", "english":
		return "en", nil
	case "id", "indonesian":
		return "id", nil
	default:
		return "", fmt.Errorf("pilihan bahasa tidak valid: %s", raw)
	}
}

func (r *UserRepository) UpdateUserSettings(ctx context.Context, userID int64, upd UserSettingsUpdate) error {
	if r.db == nil || userID <= 0 {
		return errors.New("database tidak tersedia")
	}

	lang, err := normalizeReplyLang(upd.ReplyLang)
	if err != nil {
		return err
	}

	_, err = r.db.Exec(ctx, `
        UPDATE users
        SET reply_lang = $1,
            voice_enabled = $2,
            daily_reminder_enabled = $3,
            dark_mode_enabled = $4
        WHERE id = $5
    `, lang, upd.VoiceEnabled, upd.DailyReminderEnabled, upd.DarkModeEnabled, userID)
	if err != nil {
		return fmt.Errorf("gagal memperbarui pengaturan pengguna: %w", err)
	}
	return nil
}

func (r *UserRepository) EnsureUserProfileColumns(ctx context.Context) {
	if r.db == nil {
		return
	}
	_, _ = r.db.Exec(ctx, `
        ALTER TABLE users
            ADD COLUMN IF NOT EXISTS name TEXT NOT NULL DEFAULT '',
            ADD COLUMN IF NOT EXISTS age INT NOT NULL DEFAULT 0,
            ADD COLUMN IF NOT EXISTS education_level TEXT NOT NULL DEFAULT 'Kuliah',
            ADD COLUMN IF NOT EXISTS school_name TEXT NOT NULL DEFAULT '',
            ADD COLUMN IF NOT EXISTS avatar_url TEXT NOT NULL DEFAULT '',
            ADD COLUMN IF NOT EXISTS daily_reminder_enabled BOOLEAN NOT NULL DEFAULT true,
            ADD COLUMN IF NOT EXISTS dark_mode_enabled BOOLEAN NOT NULL DEFAULT false,
            ADD COLUMN IF NOT EXISTS reply_lang TEXT NOT NULL DEFAULT 'bilingual',
            ADD COLUMN IF NOT EXISTS voice_enabled BOOLEAN NOT NULL DEFAULT true;
    `)
}

type UserLiveMetrics struct {
	StreakDays    int    `json:"streak_days"`
	TotalPractice string `json:"total_practice"`
	WordsLearned  int    `json:"words_learned"`
}

type WeekDayProgress struct {
	Short string `json:"short"`
	Full  string `json:"full"`
	Done  bool   `json:"done"`
}

type UserDashboardSummary struct {
	Streak           int               `json:"streak"`
	ExchangesToday   int               `json:"exchanges_today"`
	DailyGoal        int               `json:"daily_goal"`
	CorrectionsToday int               `json:"corrections_today"`
	WordsLearned     int               `json:"words_learned"`
	HasPlacement     bool              `json:"has_placement"`
	CurrentBand      float64           `json:"current_band"`
	CurrentBandStr   string            `json:"current_band_str"`
	TargetBand       float64           `json:"target_band"`
	TargetBandStr    string            `json:"target_band_str"`
	ExamLabel        string            `json:"exam_label"`
	WeeksCount       int               `json:"weeks_count"`
	ProgressPct      int               `json:"progress_pct"`
	TargetDateLabel  string            `json:"target_date_label"`
	WeekDays         []WeekDayProgress `json:"week_days"`
	CompletedDays    int               `json:"completed_days"`
}

func (r *UserRepository) GetUserLiveMetrics(ctx context.Context, userID int64) UserLiveMetrics {
	m := UserLiveMetrics{
		StreakDays:    0,
		TotalPractice: "0.0h",
		WordsLearned:  0,
	}
	if r.db == nil || userID <= 0 {
		return m
	}

	var totalSec int64
	_ = r.db.QueryRow(ctx, `
        SELECT COALESCE(SUM(duration_sec), 0)
        FROM attempts
        WHERE user_id = $1
    `, userID).Scan(&totalSec)

	hours := float64(totalSec) / 3600.0
	tenths := int(hours*10 + 0.5)
	whole := tenths / 10
	frac := tenths % 10
	m.TotalPractice = intToStr(whole) + "." + intToStr(frac) + "h"

	_ = r.db.QueryRow(ctx, `
        SELECT COALESCE(
            (SELECT streak FROM daily_progress WHERE user_id = $1 AND day = CURRENT_DATE AND completed = TRUE),
            (SELECT streak FROM daily_progress WHERE user_id = $1 AND day = CURRENT_DATE - INTERVAL '1 day' AND completed = TRUE),
            0
        )
    `, userID).Scan(&m.StreakDays)

	_ = r.db.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM user_vocabulary
        WHERE user_id = $1
    `, userID).Scan(&m.WordsLearned)

	return m
}

func (r *UserRepository) GetUserDashboardData(ctx context.Context, userID int64) UserDashboardSummary {
	d := UserDashboardSummary{
		DailyGoal:       10,
		CurrentBandStr:  "—",
		TargetBand:      7.0,
		TargetBandStr:   "7.0",
		ExamLabel:       "IELTS Academic",
		WeeksCount:      4,
		ProgressPct:     0,
		TargetDateLabel: "Belum ada placement test",
		WeekDays: []WeekDayProgress{
			{Short: "M", Full: "Mon"},
			{Short: "T", Full: "Tue"},
			{Short: "W", Full: "Wed"},
			{Short: "T", Full: "Thu"},
			{Short: "F", Full: "Fri"},
			{Short: "S", Full: "Sat"},
			{Short: "S", Full: "Sun"},
		},
	}
	if r.db == nil || userID <= 0 {
		return d
	}

	_ = r.db.QueryRow(ctx, `
        SELECT COALESCE(exchanges, 0), COALESCE(corrections, 0)
        FROM daily_progress
        WHERE user_id = $1 AND day = CURRENT_DATE
    `, userID).Scan(&d.ExchangesToday, &d.CorrectionsToday)

	_ = r.db.QueryRow(ctx, `
        SELECT COALESCE(
            (SELECT streak FROM daily_progress WHERE user_id = $1 AND day = CURRENT_DATE AND completed = TRUE),
            (SELECT streak FROM daily_progress WHERE user_id = $1 AND day = CURRENT_DATE - INTERVAL '1 day' AND completed = TRUE),
            0
        )
    `, userID).Scan(&d.Streak)

	_ = r.db.QueryRow(ctx, `
        SELECT COUNT(*) FROM user_vocabulary WHERE user_id = $1
    `, userID).Scan(&d.WordsLearned)

	var examID string
	var estBand float64
	if err := r.db.QueryRow(ctx, `
        SELECT exam_id, estimated_band
        FROM placements
        WHERE user_id = $1
        ORDER BY created_at DESC
        LIMIT 1
    `, userID).Scan(&examID, &estBand); err == nil && estBand > 0 {
		d.HasPlacement = true
		d.CurrentBand = estBand
		if strings.Contains(strings.ToLower(examID), "toefl") {
			d.ExamLabel = "TOEFL iBT"
			d.CurrentBandStr = strconv.Itoa(int(estBand + 0.5))
			d.TargetBand = 100
			d.TargetBandStr = "100"
		} else {
			d.ExamLabel = "IELTS Academic"
			d.CurrentBandStr = fmt.Sprintf("%.1f", estBand)
			d.TargetBand = 7.5
			d.TargetBandStr = "7.5"
		}
	}

	var planExamID string
	var planTarget float64
	var planWeeks int
	var planCreated time.Time
	if err := r.db.QueryRow(ctx, `
        SELECT exam_id, target_band, COALESCE(NULLIF(weeks_count, 0), weeks, 4), created_at
        FROM study_plans
        WHERE user_id = $1 AND active = TRUE
        ORDER BY created_at DESC
        LIMIT 1
    `, userID).Scan(&planExamID, &planTarget, &planWeeks, &planCreated); err == nil && planTarget > 0 {
		d.TargetBand = planTarget
		d.WeeksCount = planWeeks
		if strings.Contains(strings.ToLower(planExamID), "toefl") {
			d.ExamLabel = "TOEFL iBT"
			d.TargetBandStr = strconv.Itoa(int(planTarget + 0.5))
		} else {
			d.ExamLabel = "IELTS Academic"
			d.TargetBandStr = fmt.Sprintf("%.1f", planTarget)
		}
		targetDate := planCreated.AddDate(0, 0, planWeeks*7)
		d.TargetDateLabel = "Target: " + targetDate.Format("02 Jan 2006")
	}

	if d.HasPlacement && d.TargetBand > 0 {
		pct := int((d.CurrentBand / d.TargetBand) * 100)
		if pct > 100 {
			pct = 100
		}
		if pct < 0 {
			pct = 0
		}
		d.ProgressPct = pct
	}

	rows, err := r.db.Query(ctx, `
        SELECT EXTRACT(ISODOW FROM day)::int AS dow
        FROM daily_progress
        WHERE user_id = $1
          AND day >= date_trunc('week', CURRENT_DATE)::date
          AND day < (date_trunc('week', CURRENT_DATE) + INTERVAL '7 days')::date
          AND (completed = TRUE OR exchanges > 0)
        UNION
        SELECT EXTRACT(ISODOW FROM created_at)::int
        FROM attempts
        WHERE user_id = $1 AND created_at >= date_trunc('week', CURRENT_DATE)
    `, userID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var dow int
			if scanErr := rows.Scan(&dow); scanErr == nil && dow >= 1 && dow <= 7 {
				d.WeekDays[dow-1].Done = true
			}
		}
	}
	for _, wd := range d.WeekDays {
		if wd.Done {
			d.CompletedDays++
		}
	}

	return d
}

func intToStr(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}
