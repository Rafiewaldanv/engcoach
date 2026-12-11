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

func (r *ExamRepository) GetUserProgress(ctx context.Context, userID int64, examID string) (map[string]float64, error) {
	progress := map[string]float64{
		"reading":   0,
		"listening": 0,
		"writing":   0,
		"speaking":  0,
	}

	query := `
        SELECT a.section, COALESCE(ROUND(AVG(a.score)::numeric, 1), 0)
        FROM attempts a
        JOIN questions q ON q.id = a.question_id
        WHERE a.user_id = $1
          AND ($2 = '' OR q.exam_id = $2)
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
