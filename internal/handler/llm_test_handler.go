package handler

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/service/llm"
)

type LLMTestHandler struct {
	LLM llm.Client
}

type llmPingRequest struct {
	Message string `json:"message"`
}

// POST /api/llm/ping
func (h *LLMTestHandler) Ping(c echo.Context) error {
	var req llmPingRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "format JSON tidak valid",
		})
	}

	req.Message = strings.TrimSpace(req.Message)
	if req.Message == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "field 'message' wajib diisi",
		})
	}

	msgs := []llm.ChatMessage{
		{
			Role:    "system",
			Content: "You are EngCoach, a friendly English tutor. Reply concisely.",
		},
		{
			Role:    "user",
			Content: req.Message,
		},
	}

	reply, err := h.LLM.Chat(c.Request().Context(), msgs)
	if err != nil {
		return c.JSON(http.StatusBadGateway, map[string]string{
			"error": err.Error(),
		})
	}

	return c.JSON(http.StatusOK, map[string]string{
		"reply": reply,
	})
}
