package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/service"
)

type DictionaryHandler struct {
	DictService *service.DictionaryService
}

// GET /api/dictionary?q=word (Protected)
func (h *DictionaryHandler) Lookup(c echo.Context) error {
	q := strings.TrimSpace(c.QueryParam("q"))
	if q == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "parameter query 'q' wajib diisi",
		})
	}

	entry, err := h.DictService.Lookup(c.Request().Context(), q)
	if err != nil {
		if errors.Is(err, service.ErrWordNotFound) {
			return c.JSON(http.StatusNotFound, map[string]string{
				"error": "kata tidak ditemukan",
			})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "gagal mencari kata: " + err.Error(),
		})
	}

	if entry.Cached {
		c.Response().Header().Set("X-Cache", "HIT")
	} else {
		c.Response().Header().Set("X-Cache", "MISS")
	}

	return c.JSON(http.StatusOK, entry)
}
