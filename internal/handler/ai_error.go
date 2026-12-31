package handler

import (
	"errors"
	"net/http"

	"github.com/labstack/echo/v4"

	"github.com/username/engcoach/internal/service/llm"
)

// aiError memberi tahu pengguna bila jatah AI habis; kesalahan lain memakai pesan fallback.
func aiError(c echo.Context, err error, fallback string) error {
	var limited *llm.RateLimitError
	if errors.As(err, &limited) {
		return c.JSON(http.StatusServiceUnavailable, map[string]string{"error": limited.Error()})
	}
	return c.JSON(http.StatusInternalServerError, map[string]string{"error": fallback})
}
