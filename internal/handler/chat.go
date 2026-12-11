package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/service"
)

type ChatHandler struct {
	ChatService *service.ChatService
}

type chatStreamRequest struct {
	ConversationID int64  `json:"conversation_id"`
	Scenario       string `json:"scenario"`
	Message        string `json:"message"`
	Initiate       bool   `json:"initiate"`
}

// POST /api/chat/stream (Protected)
func (h *ChatHandler) Stream(c echo.Context) error {
	userID, ok := c.Get("user_id").(int64)
	if !ok || userID == 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{
			"error": "unauthorized",
		})
	}

	var req chatStreamRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "format request JSON tidak valid",
		})
	}

	if !req.Initiate && strings.TrimSpace(req.Message) == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "message wajib diisi",
		})
	}

	res := c.Response()
	res.Header().Set(echo.HeaderContentType, "text/event-stream")
	res.Header().Set("Cache-Control", "no-cache")
	res.Header().Set("Connection", "keep-alive")
	res.Header().Set("X-Accel-Buffering", "no")
	res.WriteHeader(http.StatusOK)
	res.Flush()

	eventCh, errCh := h.ChatService.SendMessage(
		c.Request().Context(),
		userID,
		req.ConversationID,
		req.Scenario,
		req.Message,
		req.Initiate,
	)

	for eventCh != nil || errCh != nil {
		select {
		case <-c.Request().Context().Done():
			return nil

		case ev, ok := <-eventCh:
			if !ok {
				eventCh = nil
				continue
			}
			payload, err := json.Marshal(ev.Data)
			if err != nil {
				continue
			}
			fmt.Fprintf(res.Writer, "event: %s\ndata: %s\n\n", ev.Type, string(payload))
			res.Flush()

		case err, ok := <-errCh:
			if !ok {
				errCh = nil
				continue
			}
			if err != nil {
				errPayload, _ := json.Marshal(map[string]string{"error": err.Error()})
				fmt.Fprintf(res.Writer, "event: error\ndata: %s\n\n", string(errPayload))
				res.Flush()
			}
		}
	}

	return nil
}

// GET /api/chat/history/:id (Protected)
func (h *ChatHandler) History(c echo.Context) error {
	userID, ok := c.Get("user_id").(int64)
	if !ok || userID == 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{
			"error": "unauthorized",
		})
	}

	convID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || convID <= 0 {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "conversation id tidak valid",
		})
	}

	messages, err := h.ChatService.GetHistory(c.Request().Context(), userID, convID)
	if err != nil {
		if errors.Is(err, service.ErrConversationNotFound) {
			return c.JSON(http.StatusNotFound, map[string]string{
				"error": "percakapan tidak ditemukan",
			})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "gagal memuat riwayat percakapan",
		})
	}

	return c.JSON(http.StatusOK, map[string]any{
		"conversation_id": convID,
		"messages":        messages,
	})
}
