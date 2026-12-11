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
			"error": "gagal mencari kata",
		})
	}

	if entry.Cached {
		c.Response().Header().Set("X-Cache", "HIT")
	} else {
		c.Response().Header().Set("X-Cache", "MISS")
	}

	return c.JSON(http.StatusOK, entry)
}

// GET /api/dictionary/list (Protected)
func (h *DictionaryHandler) ListSaved(c echo.Context) error {
	userID := extractUserID(c)
	if userID <= 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	}

	words, err := h.DictService.ListSavedWords(c.Request().Context(), userID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "gagal memuat daftar kata"})
	}

	return c.JSON(http.StatusOK, map[string]any{
		"words": words,
	})
}

// POST /api/dictionary/save (Protected)
func (h *DictionaryHandler) SaveWord(c echo.Context) error {
	userID := extractUserID(c)
	if userID <= 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	}

	var req service.SavedVocabItem
	if err := c.Bind(&req); err != nil || strings.TrimSpace(req.Word) == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "data kata tidak valid"})
	}

	saved, err := h.DictService.SaveWord(c.Request().Context(), userID, req)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "gagal menyimpan kata"})
	}

	return c.JSON(http.StatusOK, map[string]any{
		"status": "saved",
		"word":   saved,
	})
}
