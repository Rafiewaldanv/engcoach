package handler

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/service"
)

type SpeakingHandler struct {
	svc *service.SpeakingService
}

func NewSpeakingHandler(svc *service.SpeakingService) *SpeakingHandler {
	return &SpeakingHandler{svc: svc}
}

// GET /exam/speaking (protected) — pilih part (default arahkan ke halaman pemilih part / Part 2)
func (h *SpeakingHandler) ShowSpeakingHub(c echo.Context) error {
	email, _ := c.Get("email").(string)
	initial := "U"
	if len(email) > 0 {
		initial = strings.ToUpper(email[:1])
	}

	q, err := h.svc.GetSpeakingQuestionByPart(c.Request().Context(), "part2")
	if err != nil {
		return c.String(http.StatusInternalServerError, "Gagal memuat speaking prompt: "+err.Error())
	}

	return c.Render(http.StatusOK, "exam_speaking.html", map[string]any{
		"Title":       "Speaking Practice — EngCoach",
		"UserInitial": initial,
		"CurrentPath": "/exam",
		"Question":    q,
		"ShowHub":     true,
	})
}

// GET /exam/speaking/:part (protected) — render exam_speaking.html dengan cue card
func (h *SpeakingHandler) ShowSpeakingPart(c echo.Context) error {
	part := c.Param("part")
	email, _ := c.Get("email").(string)
	initial := "U"
	if len(email) > 0 {
		initial = strings.ToUpper(email[:1])
	}

	q, err := h.svc.GetSpeakingQuestionByPart(c.Request().Context(), part)
	if err != nil {
		return c.String(http.StatusInternalServerError, "Gagal memuat cue card speaking: "+err.Error())
	}

	return c.Render(http.StatusOK, "exam_speaking.html", map[string]any{
		"Title":       "Speaking · " + q.PartLabel + " — EngCoach",
		"UserInitial": initial,
		"CurrentPath": "/exam",
		"Question":    q,
		"ShowHub":     false,
	})
}

type submitSpeakingRequest struct {
	QuestionID  int64   `json:"question_id"`
	Part        string  `json:"part"`
	Question    string  `json:"question"`
	Transcript  string  `json:"transcript"`
	DurationSec int     `json:"duration_sec"`
	WPM         float64 `json:"wpm"`
	Fillers     int     `json:"fillers"`
}

// POST /api/exam/speaking/submit (protected)
func (h *SpeakingHandler) SubmitSpeaking(c echo.Context) error {
	userID, ok := c.Get("user_id").(int64)
	if !ok || userID == 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	}

	var req submitSpeakingRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "format request tidak valid"})
	}

	if strings.TrimSpace(req.Transcript) == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "transkrip tidak boleh kosong"})
	}

	ctx := c.Request().Context()
	examID := "ielts_academic"
	part := req.Part
	promptText := req.Question

	if req.QuestionID > 0 {
		if q, err := h.svc.GetSpeakingQuestionByID(ctx, req.QuestionID); err == nil && q != nil {
			examID = q.ExamID
			if part == "" {
				part = q.PartLabel
			}
			if promptText == "" {
				promptText = q.PromptText
			}
		}
	}
	if part == "" {
		part = "Part 2"
	}
	if promptText == "" {
		promptText = "Describe a place you like to visit"
	}

	feedback, err := h.svc.ScoreSpeakingWithQuestion(
		ctx,
		userID,
		req.QuestionID,
		examID,
		part,
		promptText,
		req.Transcript,
		req.DurationSec,
		req.WPM,
		req.Fillers,
	)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
	}

	return c.JSON(http.StatusOK, map[string]any{
		"question_id": req.QuestionID,
		"part":        part,
		"transcript":  req.Transcript,
		"feedback":    feedback,
	})
}
