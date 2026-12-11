package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/username/engcoach/internal/model"
)

const DailyGoalExchanges = 10

var ErrDailyGoalNotReached = errors.New("target latihan harian belum tercapai")

type MistakeSummary struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
}

type DailyStats struct {
	Exchanges   int              `json:"exchanges"`
	Goal        int              `json:"goal"`
	Corrections int              `json:"corrections"`
	Streak      int              `json:"streak"`
	Completed   bool             `json:"completed"`
	TopMistakes []MistakeSummary `json:"top_mistakes"`
}

type DailyService struct {
	db *pgxpool.Pool
}

func NewDailyService(db *pgxpool.Pool) *DailyService {
	return &DailyService{db: db}
}

// GetTodayScenario merotasi skenario harian berdasarkan (day-of-year % count) sesuai level user
func (s *DailyService) GetTodayScenario(ctx context.Context, userID int64) (*model.Scenario, error) {
	var userLevel string
	err := s.db.QueryRow(ctx, `SELECT level FROM users WHERE id = $1`, userID).Scan(&userLevel)
	if err != nil {
		userLevel = "beginner"
	}

	rows, err := s.db.Query(ctx, `
        SELECT id, title_en, title_id, opening_prompt, system_prompt, level
        FROM scenarios
        WHERE level = $1
        ORDER BY id ASC
    `, userLevel)
	if err != nil {
		return nil, fmt.Errorf("gagal memuat skenario: %w", err)
	}

	var scenarios []model.Scenario
	for rows.Next() {
		var sc model.Scenario
		if err := rows.Scan(&sc.ID, &sc.TitleEN, &sc.TitleID, &sc.OpeningPrompt, &sc.SystemPrompt, &sc.Level); err == nil {
			scenarios = append(scenarios, sc)
		}
	}
	rows.Close()

	// Fallback ke semua skenario jika level tertentu kosong
	if len(scenarios) == 0 {
		allRows, err := s.db.Query(ctx, `
            SELECT id, title_en, title_id, opening_prompt, system_prompt, level
            FROM scenarios
            ORDER BY id ASC
        `)
		if err != nil {
			return nil, fmt.Errorf("gagal memuat semua skenario: %w", err)
		}
		for allRows.Next() {
			var sc model.Scenario
			if err := allRows.Scan(&sc.ID, &sc.TitleEN, &sc.TitleID, &sc.OpeningPrompt, &sc.SystemPrompt, &sc.Level); err == nil {
				scenarios = append(scenarios, sc)
			}
		}
		allRows.Close()
	}

	if len(scenarios) == 0 {
		return nil, fmt.Errorf("belum ada skenario tersedia di database")
	}

	dayOfYear := time.Now().YearDay()
	selected := scenarios[dayOfYear%len(scenarios)]
	return &selected, nil
}

// RecordExchange menambah jumlah percakapan hari ini & otomatis mark completed jika >= 10
func (s *DailyService) RecordExchange(ctx context.Context, userID int64) error {
	var exchanges int
	var completed bool

	err := s.db.QueryRow(ctx, `
        INSERT INTO daily_progress (user_id, day, exchanges, corrections, streak, completed)
        VALUES ($1, CURRENT_DATE, 1, 0, 0, FALSE)
        ON CONFLICT (user_id, day) DO UPDATE
        SET exchanges = daily_progress.exchanges + 1
        RETURNING exchanges, completed
    `, userID).Scan(&exchanges, &completed)
	if err != nil {
		return fmt.Errorf("gagal mencatat daily exchange: %w", err)
	}

	if exchanges >= DailyGoalExchanges && !completed {
		if _, err := s.UpdateStreak(ctx, userID); err != nil {
			return err
		}
	}
	return nil
}

// RecordCorrections menambah hitungan koreksi grammar hari ini
func (s *DailyService) RecordCorrections(ctx context.Context, userID int64, count int) {
	if count <= 0 {
		return
	}
	_, _ = s.db.Exec(ctx, `
        INSERT INTO daily_progress (user_id, day, exchanges, corrections, streak, completed)
        VALUES ($1, CURRENT_DATE, 0, $2, 0, FALSE)
        ON CONFLICT (user_id, day) DO UPDATE
        SET corrections = daily_progress.corrections + EXCLUDED.corrections
    `, userID, count)
}

// CompleteToday memverifikasi jumlah percakapan hari ini >= DailyGoalExchanges sebelum menaikkan streak
func (s *DailyService) CompleteToday(ctx context.Context, userID int64) (int, error) {
	var exchanges int
	var completed bool
	err := s.db.QueryRow(ctx, `
        SELECT exchanges, completed
        FROM daily_progress
        WHERE user_id = $1 AND day = CURRENT_DATE
    `, userID).Scan(&exchanges, &completed)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("%w: selesaikan minimal %d percakapan hari ini terlebih dahulu", ErrDailyGoalNotReached, DailyGoalExchanges)
		}
		return 0, fmt.Errorf("gagal memeriksa progres harian: %w", err)
	}

	if exchanges < DailyGoalExchanges {
		return 0, fmt.Errorf("%w: baru %d dari %d percakapan hari ini", ErrDailyGoalNotReached, exchanges, DailyGoalExchanges)
	}

	return s.UpdateStreak(ctx, userID)
}

// UpdateStreak mengecek hari kemarin: jika kemarin completed -> streak++, jika bolong -> reset ke 1
func (s *DailyService) UpdateStreak(ctx context.Context, userID int64) (int, error) {
	var yesterdayCompleted bool
	var yesterdayStreak int

	err := s.db.QueryRow(ctx, `
        SELECT completed, streak
        FROM daily_progress
        WHERE user_id = $1 AND day = CURRENT_DATE - INTERVAL '1 day'
    `, userID).Scan(&yesterdayCompleted, &yesterdayStreak)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("gagal mengecek streak kemarin: %w", err)
	}

	newStreak := 1
	if err == nil && yesterdayCompleted {
		if yesterdayStreak < 1 {
			yesterdayStreak = 1
		}
		newStreak = yesterdayStreak + 1
	}

	_, err = s.db.Exec(ctx, `
        INSERT INTO daily_progress (user_id, day, exchanges, corrections, streak, completed)
        VALUES ($1, CURRENT_DATE, 0, 0, $2, TRUE)
        ON CONFLICT (user_id, day) DO UPDATE
        SET completed = TRUE,
            streak = GREATEST(daily_progress.streak, EXCLUDED.streak)
    `, userID, newStreak)
	if err != nil {
		return 0, fmt.Errorf("gagal memperbarui streak: %w", err)
	}

	return newStreak, nil
}

// GetStats mengambil statistik latihan hari ini, streak aktif, dan kategori kesalahan terbanyak
func (s *DailyService) GetStats(ctx context.Context, userID int64) (DailyStats, error) {
	stats := DailyStats{
		Goal:        DailyGoalExchanges,
		TopMistakes: make([]MistakeSummary, 0),
	}

	err := s.db.QueryRow(ctx, `
        SELECT exchanges, corrections, streak, completed
        FROM daily_progress
        WHERE user_id = $1 AND day = CURRENT_DATE
    `, userID).Scan(&stats.Exchanges, &stats.Corrections, &stats.Streak, &stats.Completed)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return stats, fmt.Errorf("gagal memuat daily progress: %w", err)
	}

	// Jika hari ini belum completed, tampilkan streak aktif dari kemarin jika kemarin completed
	if !stats.Completed && stats.Streak == 0 {
		var yCompleted bool
		var yStreak int
		yErr := s.db.QueryRow(ctx, `
            SELECT completed, streak
            FROM daily_progress
            WHERE user_id = $1 AND day = CURRENT_DATE - INTERVAL '1 day'
        `, userID).Scan(&yCompleted, &yStreak)
		if yErr == nil && yCompleted {
			stats.Streak = yStreak
		}
	}

	// Agregasi top mistake categories dari riwayat koreksi user
	rows, err := s.db.Query(ctx, `
        SELECT COALESCE(elem->>'category', 'grammar') AS category, COUNT(*) AS cnt
        FROM messages m
        JOIN conversations c ON c.id = m.conversation_id
        CROSS JOIN LATERAL jsonb_array_elements(m.corrections) AS elem
        WHERE c.user_id = $1
          AND m.role = 'assistant'
          AND m.corrections IS NOT NULL
          AND jsonb_typeof(m.corrections) = 'array'
        GROUP BY category
        ORDER BY cnt DESC
        LIMIT 3
    `, userID)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var ms MistakeSummary
			if scanErr := rows.Scan(&ms.Category, &ms.Count); scanErr == nil {
				stats.TopMistakes = append(stats.TopMistakes, ms)
			}
		}
	}

	return stats, nil
}
