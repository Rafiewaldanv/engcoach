package middleware

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/service"
)

func JWTAuth(secret string) echo.MiddlewareFunc {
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

			userID, err := service.ParseJWT(tokenStr, secret)
			if err != nil {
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
