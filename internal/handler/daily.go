package handler

import (
	"errors"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/service"
)

type DailyHandler struct {
	DailyService *service.DailyService
}

// GET /api/daily/today (Protected)
func (h *DailyHandler) Today(c echo.Context) error {
	userID, ok := c.Get("user_id").(int64)
	if !ok || userID == 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{
			"error": "unauthorized",
		})
	}

	ctx := c.Request().Context()
	scenario, err := h.DailyService.GetTodayScenario(ctx, userID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "gagal memuat skenario harian: " + err.Error(),
		})
	}

	stats, err := h.DailyService.GetStats(ctx, userID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "gagal memuat statistik harian: " + err.Error(),
		})
	}

	return c.JSON(http.StatusOK, map[string]any{
		"scenario": scenario,
		"progress": map[string]any{
			"exchanges":   stats.Exchanges,
			"goal":        stats.Goal,
			"corrections": stats.Corrections,
			"completed":   stats.Completed,
		},
		"streak":       stats.Streak,
		"top_mistakes": stats.TopMistakes,
	})
}

// POST /api/daily/complete (Protected)
func (h *DailyHandler) Complete(c echo.Context) error {
	userID, ok := c.Get("user_id").(int64)
	if !ok || userID == 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{
			"error": "unauthorized",
		})
	}

	ctx := c.Request().Context()
	streak, err := h.DailyService.CompleteToday(ctx, userID)
	if err != nil {
		if errors.Is(err, service.ErrDailyGoalNotReached) {
			return c.JSON(http.StatusBadRequest, map[string]string{
				"error": err.Error(),
			})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "gagal menyelesaikan target harian: " + err.Error(),
		})
	}

	stats, _ := h.DailyService.GetStats(ctx, userID)
	return c.JSON(http.StatusOK, map[string]any{
		"completed": true,
		"streak":    streak,
		"stats":     stats,
	})
}
