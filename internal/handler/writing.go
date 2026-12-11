package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/service"
)

type WritingHandler struct {
	svc *service.WritingService
}

func NewWritingHandler(svc *service.WritingService) *WritingHandler {
	return &WritingHandler{svc: svc}
}

// GET /exam/writing (protected)
func (h *WritingHandler) ListWritingPage(c echo.Context) error {
	email, _ := c.Get("email").(string)
	initial := "U"
	if len(email) > 0 {
		initial = strings.ToUpper(email[:1])
	}

	questions, err := h.svc.ListWritingQuestions(c.Request().Context())
	if err != nil {
		return c.String(http.StatusInternalServerError, "Gagal memuat soal writing: "+err.Error())
	}

	return c.Render(http.StatusOK, "exam_writing_list.html", map[string]any{
		"Title":       "Writing Lab — EngCoach",
		"UserInitial": initial,
		"CurrentPath": "/exam",
		"Questions":   questions,
	})
}

// GET /exam/writing/:id (protected)
func (h *WritingHandler) ShowWritingEditor(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return c.Redirect(http.StatusSeeOther, "/exam/writing")
	}

	userID, _ := c.Get("user_id").(int64)
	email, _ := c.Get("email").(string)
	initial := "U"
	if len(email) > 0 {
		initial = strings.ToUpper(email[:1])
	}

	ctx := c.Request().Context()
	question, err := h.svc.GetWritingQuestion(ctx, id)
	if err != nil {
		return c.Redirect(http.StatusSeeOther, "/exam/writing")
	}

	attempts, _ := h.svc.ListUserAttempts(ctx, userID, id)

	return c.Render(http.StatusOK, "exam_writing.html", map[string]any{
		"Title":       question.Title + " — EngCoach",
		"UserInitial": initial,
		"CurrentPath": "/exam",
		"Question":    question,
		"Attempts":    attempts,
	})
}

type submitWritingRequest struct {
	QuestionID  int64  `json:"question_id"`
	Essay       string `json:"essay"`
	DurationSec int    `json:"duration_sec"`
}

// POST /api/exam/writing/submit (protected)
func (h *WritingHandler) SubmitWriting(c echo.Context) error {
	userID, ok := c.Get("user_id").(int64)
	if !ok || userID == 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	}

	var req submitWritingRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "format request tidak valid"})
	}

	if req.QuestionID <= 0 || strings.TrimSpace(req.Essay) == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "question_id dan essay wajib diisi"})
	}

	ctx := c.Request().Context()
	q, err := h.svc.GetWritingQuestion(ctx, req.QuestionID)
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "soal writing tidak ditemukan"})
	}

	feedback, err := h.svc.ScoreEssayWithQuestion(
		ctx,
		userID,
		q.ID,
		q.ExamID,
		q.TaskType,
		q.PromptText,
		req.Essay,
		req.DurationSec,
	)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
	}

	return c.JSON(http.StatusOK, map[string]any{
		"question_id": q.ID,
		"exam_id":     q.ExamID,
		"feedback":    feedback,
	})
}
