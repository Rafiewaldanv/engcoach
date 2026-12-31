package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/username/engcoach/internal/model"
)

type ExamRepository struct {
	db *pgxpool.Pool
}

func NewExamRepository(db *pgxpool.Pool) *ExamRepository {
	return &ExamRepository{db: db}
}

func (r *ExamRepository) GetQuestions(ctx context.Context, examID, section string, limit int, difficulty string) ([]model.Question, error) {
	if limit <= 0 {
		limit = 10
	}

	query := `
        SELECT id, exam_id, section, task_type, difficulty, payload, tags, created_at
        FROM questions
        WHERE exam_id = $1
          AND ($2 = '' OR section = $2)
          AND ($3 = '' OR difficulty = $3)
        ORDER BY created_at DESC, id ASC
        LIMIT $4
    `

	rows, err := r.db.Query(ctx, query, examID, section, difficulty, limit)
	if err != nil {
		return nil, fmt.Errorf("query questions: %w", err)
	}
	defer rows.Close()

	var questions []model.Question
	for rows.Next() {
		var q model.Question
		if err := rows.Scan(
			&q.ID,
			&q.ExamID,
			&q.Section,
			&q.TaskType,
			&q.Difficulty,
			&q.Payload,
			&q.Tags,
			&q.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan question: %w", err)
		}
		questions = append(questions, q)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate questions: %w", err)
	}

	return questions, nil
}

// sectionScoreSQL menyamakan skala TOEFL: penilai AI memakai 0-5 (writing) dan 0-4 (speaking), dashboard memakai 0-30.
const sectionScoreSQL = `CASE
    WHEN a.exam_id LIKE 'toefl%' AND a.section = 'writing' THEN a.score * 6
    WHEN a.exam_id LIKE 'toefl%' AND a.section = 'speaking' THEN a.score * 7.5
    ELSE a.score END`

type ExamDay struct {
	Label string   `json:"label"`
	Score *float64 `json:"score"`
}

type ExamActivity struct {
	Week      []ExamDay      `json:"week"`
	WeekHours float64        `json:"week_hours"`
	Today     map[string]int `json:"today"`
	Total     int            `json:"total"`
}

// GetExamActivity merangkum latihan ujian tujuh hari terakhir dari jawaban yang benar-benar tersimpan.
func (r *ExamRepository) GetExamActivity(ctx context.Context, userID int64, examID string) (*ExamActivity, error) {
	act := &ExamActivity{Week: []ExamDay{}, Today: map[string]int{}}
	rows, err := r.db.Query(ctx, `
        SELECT (ARRAY['Min','Sen','Sel','Rab','Kam','Jum','Sab'])[EXTRACT(DOW FROM d)::int + 1], ROUND(AVG(`+sectionScoreSQL+`)::numeric, 1)::float8, COALESCE(SUM(a.duration_sec), 0)::float8 / 3600
        FROM generate_series(CURRENT_DATE - 6, CURRENT_DATE, INTERVAL '1 day') d
        LEFT JOIN attempts a ON a.created_at::date = d::date AND a.user_id = $1 AND a.exam_id = $2
        GROUP BY d ORDER BY d
    `, userID, examID)
	if err != nil {
		return nil, fmt.Errorf("query exam week: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var day ExamDay
		var hours float64
		if err := rows.Scan(&day.Label, &day.Score, &hours); err != nil {
			return nil, fmt.Errorf("scan exam week: %w", err)
		}
		act.Week = append(act.Week, day)
		act.WeekHours += hours
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate exam week: %w", err)
	}

	counts, err := r.db.Query(ctx, `
        SELECT section, COUNT(*) FILTER (WHERE created_at::date = CURRENT_DATE)::int, COUNT(*)::int
        FROM attempts WHERE user_id = $1 AND exam_id = $2 GROUP BY section
    `, userID, examID)
	if err != nil {
		return nil, fmt.Errorf("query exam counts: %w", err)
	}
	defer counts.Close()
	for counts.Next() {
		var section string
		var today, total int
		if err := counts.Scan(&section, &today, &total); err != nil {
			return nil, fmt.Errorf("scan exam counts: %w", err)
		}
		act.Today[section] = today
		act.Total += total
	}
	return act, counts.Err()
}

func (r *ExamRepository) GetUserProgress(ctx context.Context, userID int64, examID string) (map[string]float64, error) {
	progress := map[string]float64{
		"reading":   0,
		"listening": 0,
		"writing":   0,
		"speaking":  0,
	}

	query := `
        SELECT a.section, COALESCE(ROUND(AVG(` + sectionScoreSQL + `)::numeric, 1), 0)
        FROM attempts a
        WHERE a.user_id = $1
          AND ($2 = '' OR a.exam_id = $2)
        GROUP BY a.section
    `

	rows, err := r.db.Query(ctx, query, userID, examID)
	if err != nil {
		return nil, fmt.Errorf("query user exam progress: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var section string
		var avgScore float64
		if err := rows.Scan(&section, &avgScore); err != nil {
			return nil, fmt.Errorf("scan user exam progress: %w", err)
		}
		progress[section] = avgScore
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user exam progress: %w", err)
	}

	return progress, nil
}
