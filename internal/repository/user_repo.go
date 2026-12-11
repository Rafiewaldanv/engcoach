package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"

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

func (r *UserRepository) GetUserLiveMetrics(ctx context.Context, userID int64) UserLiveMetrics {
	m := UserLiveMetrics{
		StreakDays:    1,
		TotalPractice: "0.0h",
		WordsLearned:  0,
	}
	if r.db == nil || userID <= 0 {
		return m
	}

	var totalSec int64
	var attemptCount int
	_ = r.db.QueryRow(ctx, `
        SELECT COALESCE(SUM(duration_sec), 0), COUNT(*)
        FROM attempts
        WHERE user_id = $1
    `, userID).Scan(&totalSec, &attemptCount)

	hours := float64(totalSec) / 3600.0
	if hours < 0.1 && attemptCount > 0 {
		hours = float64(attemptCount) * 0.15
	}
	tenths := int(hours*10 + 0.5)
	whole := tenths / 10
	frac := tenths % 10
	m.TotalPractice = intToStr(whole) + "." + intToStr(frac) + "h"

	var activeDays int
	_ = r.db.QueryRow(ctx, `
        SELECT COUNT(DISTINCT DATE(created_at))
        FROM attempts
        WHERE user_id = $1
    `, userID).Scan(&activeDays)
	if activeDays > 0 {
		m.StreakDays = activeDays
	}

	_ = r.db.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM vocabulary
        WHERE user_id = $1
    `, userID).Scan(&m.WordsLearned)

	return m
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
