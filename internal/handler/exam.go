package handler

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/repository"
)

type ExamHandler struct {
	repo *repository.ExamRepository
}

func NewExamHandler(repo *repository.ExamRepository) *ExamHandler {
	return &ExamHandler{
		repo: repo,
	}
}

// GET /exam (Protected)
func (h *ExamHandler) ShowExamPage(c echo.Context) error {
	email, _ := c.Get("email").(string)
	initial := "U"
	if len(email) > 0 {
		initial = strings.ToUpper(email[:1])
	}

	return c.Render(http.StatusOK, "exam.html", map[string]any{
		"Title":       "Exam Prep — EngCoach",
		"UserInitial": initial,
		"CurrentPath": "/exam",
	})
}

// GET /api/exam/progress?exam=X (Protected)
func (h *ExamHandler) GetProgress(c echo.Context) error {
	userID, ok := c.Get("user_id").(int64)
	if !ok || userID == 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{
			"error": "unauthorized",
		})
	}

	examID := strings.TrimSpace(c.QueryParam("exam"))
	if examID == "" {
		examID = "ielts_academic"
	}

	progress, err := h.repo.GetUserProgress(c.Request().Context(), userID, examID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "gagal memuat progress ujian: " + err.Error(),
		})
	}

	activity, err := h.repo.GetExamActivity(c.Request().Context(), userID, examID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "gagal memuat aktivitas ujian"})
	}

	return c.JSON(http.StatusOK, map[string]any{
		"exam_id":  examID,
		"progress": progress,
		"activity": activity,
	})
}
