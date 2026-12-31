package handler

import (
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/service"
	"github.com/username/engcoach/internal/service/llm"
)

const maxAudioBytes = 8 << 20

type PracticeHandler struct {
	Practice *service.PracticeService
}

// GET /practice
func (h *PageHandler) Practice(c echo.Context) error {
	user, err := h.loadUser(c)
	if err != nil {
		return c.Redirect(http.StatusFound, "/login")
	}
	return c.Render(http.StatusOK, "practice.html", h.basePageData(c, "Latihan — EngCoach", user))
}

func practiceError(c echo.Context, err error) error {
	switch {
	case errors.Is(err, service.ErrPracticeNotFound):
		return c.JSON(http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, service.ErrPracticeInput), errors.Is(err, service.ErrPracticeIncomplete):
		return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
	}
	log.Printf("[practice] %v", err)
	msg := "Server sedang bermasalah. Jawabanmu masih ada di layar, coba lagi sebentar."
	var limited *llm.RateLimitError
	if errors.As(err, &limited) {
		msg = limited.Error()
	}
	if strings.Contains(err.Error(), "transkripsi error (400)") {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Rekaman tidak terbaca. Rekam ulang."})
	}
	return c.JSON(http.StatusBadGateway, map[string]string{"error": msg})
}

// GET /api/practice/today
func (h *PracticeHandler) Today(c echo.Context) error {
	sess, cards, level, err := h.Practice.Today(c.Request().Context(), extractUserID(c))
	if err != nil {
		return practiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"session": sess, "cards": cards, "level": level})
}

// POST /api/practice
func (h *PracticeHandler) Start(c echo.Context) error {
	var req struct {
		Level string `json:"level"`
		Topic string `json:"topic"`
	}
	if err := c.Bind(&req); err != nil {
		return practiceError(c, service.ErrPracticeInput)
	}
	sess, err := h.Practice.Start(c.Request().Context(), extractUserID(c), req.Level, req.Topic)
	if err != nil {
		return practiceError(c, err)
	}
	return c.JSON(http.StatusOK, sess)
}

// POST /api/practice/:id/check dan /api/practice/:id/feedback
func (h *PracticeHandler) Answer(feedback bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			return practiceError(c, service.ErrPracticeNotFound)
		}
		var req struct {
			Step        string `json:"step"`
			Index       int    `json:"index"`
			Text        string `json:"text"`
			DurationSec int    `json:"duration_sec"`
		}
		if err := c.Bind(&req); err != nil {
			return practiceError(c, service.ErrPracticeInput)
		}
		ctx, userID := c.Request().Context(), extractUserID(c)
		var attempt *service.PracticeAttempt
		if feedback {
			attempt, err = h.Practice.Feedback(ctx, userID, id, req.Step, req.Text, req.DurationSec)
		} else {
			attempt, err = h.Practice.Check(ctx, userID, id, req.Step, req.Index, req.Text)
		}
		if err != nil {
			return practiceError(c, err)
		}
		return c.JSON(http.StatusOK, attempt)
	}
}

// POST /api/practice/:id/complete
func (h *PracticeHandler) Complete(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return practiceError(c, service.ErrPracticeNotFound)
	}
	streak, err := h.Practice.Complete(c.Request().Context(), extractUserID(c), id)
	if err != nil {
		return practiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]int{"streak": streak})
}

// POST /api/practice/cards/:id
func (h *PracticeHandler) Review(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return practiceError(c, service.ErrPracticeNotFound)
	}
	var req struct {
		Answer string `json:"answer"`
	}
	if err := c.Bind(&req); err != nil {
		return practiceError(c, service.ErrPracticeInput)
	}
	res, err := h.Practice.Review(c.Request().Context(), extractUserID(c), id, req.Answer)
	if err != nil {
		return practiceError(c, err)
	}
	return c.JSON(http.StatusOK, res)
}

// POST /api/practice/transcribe (multipart, field "audio")
func (h *PracticeHandler) Transcribe(c echo.Context) error {
	c.Request().Body = http.MaxBytesReader(c.Response(), c.Request().Body, maxAudioBytes)
	fh, err := c.FormFile("audio")
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Rekaman tidak terbaca atau terlalu besar. Rekam ulang."})
	}
	f, err := fh.Open()
	if err != nil {
		return practiceError(c, err)
	}
	defer f.Close()
	audio, err := io.ReadAll(f)
	if err != nil {
		return practiceError(c, err)
	}
	// Penyedia menentukan format dari ekstensi, jadi hanya ekstensi yang dikenal yang diteruskan.
	name := "audio.webm"
	switch {
	case strings.HasSuffix(fh.Filename, ".mp4"):
		name = "audio.mp4"
	case strings.HasSuffix(fh.Filename, ".ogg"):
		name = "audio.ogg"
	case strings.HasSuffix(fh.Filename, ".wav"):
		name = "audio.wav"
	}
	text, err := h.Practice.Transcribe(c.Request().Context(), name, audio)
	if err != nil {
		return practiceError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]string{"text": text})
}
