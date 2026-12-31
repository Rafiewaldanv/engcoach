package middleware

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/service"
)

// SessionCheck melaporkan apakah sesi pengguna yang dibuat pada issuedAt masih berlaku.
type SessionCheck func(ctx context.Context, userID int64, issuedAt time.Time) (bool, error)

func JWTAuth(secret string, sessionValid SessionCheck) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			var tokenStr string

			if cookie, err := c.Cookie("token"); err == nil && cookie.Value != "" {
				tokenStr = cookie.Value
			}

			if tokenStr == "" {
				authHeader := c.Request().Header.Get("Authorization")
				if strings.HasPrefix(authHeader, "Bearer ") {
					tokenStr = strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
				}
			}

			isAPI := strings.HasPrefix(c.Path(), "/api/") || strings.HasPrefix(c.Request().URL.Path, "/api/")

			if tokenStr == "" {
				if isAPI {
					return c.JSON(http.StatusUnauthorized, map[string]string{
						"error": "unauthorized: token tidak ditemukan",
					})
				}
				return c.Redirect(http.StatusFound, "/login")
			}

			userID, issuedAt, err := service.ParseJWT(tokenStr, secret)
			valid := err == nil
			if valid {
				if valid, err = sessionValid(c.Request().Context(), userID, issuedAt); err != nil {
					return echo.NewHTTPError(http.StatusServiceUnavailable, "server sedang bermasalah, coba lagi").SetInternal(err)
				}
			}
			if !valid {
				if isAPI {
					return c.JSON(http.StatusUnauthorized, map[string]string{
						"error": "unauthorized: token tidak valid atau kedaluwarsa",
					})
				}
				return c.Redirect(http.StatusFound, "/login")
			}

			c.Set("user_id", userID)
			return next(c)
		}
	}
}
