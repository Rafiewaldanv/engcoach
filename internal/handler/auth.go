package handler

import (
	"errors"
	"net/http"
	"net/mail"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/repository"
	"github.com/username/engcoach/internal/service"
)

type AuthHandler struct {
	DB        *pgxpool.Pool
	JWTSecret string
	AppURL    string // alamat tetap untuk tautan email dan Google, bukan dari header Host
	Dev       bool
	Mailer    *service.Mailer
	Google    GoogleOAuth
}

type authRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func isSecureCookie(c echo.Context) bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("COOKIE_SECURE")), "true") {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production") {
		return true
	}
	if c.Scheme() == "https" {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(c.Request().Header.Get("X-Forwarded-Proto")), "https")
}

func setAuthCookie(c echo.Context, token string) {
	cookie := &http.Cookie{
		Name:     "token",
		Value:    token,
		Path:     "/",
		Expires:  time.Now().Add(7 * 24 * time.Hour),
		MaxAge:   7 * 24 * 60 * 60,
		HttpOnly: true,
		Secure:   isSecureCookie(c),
		SameSite: http.SameSiteLaxMode,
	}
	c.SetCookie(cookie)
}

// POST /api/auth/register
func (h *AuthHandler) Register(c echo.Context) error {
	var req authRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "format request tidak valid",
		})
	}

	req.Email = strings.ToLower(strings.TrimSpace(req.Email))

	if addr, err := mail.ParseAddress(req.Email); err != nil || addr.Address != req.Email {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "format email tidak valid",
		})
	}

	if msg := checkPassword(req.Password); msg != "" {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": msg,
		})
	}

	hashedPw, err := service.HashPassword(req.Password)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "gagal memproses password",
		})
	}

	user, err := repository.CreateUser(c.Request().Context(), h.DB, req.Email, hashedPw)
	if err != nil {
		if errors.Is(err, repository.ErrEmailAlreadyInUse) {
			return c.JSON(http.StatusConflict, map[string]string{
				"error": "email sudah terdaftar",
			})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "gagal mendaftarkan user",
		})
	}

	token, err := service.GenerateJWT(user.ID, user.Email, h.JWTSecret)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "gagal membuat sesi login",
		})
	}

	setAuthCookie(c, token)

	return c.JSON(http.StatusCreated, map[string]interface{}{"user": user})
}

// POST /api/auth/login
func (h *AuthHandler) Login(c echo.Context) error {
	var req authRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "format request tidak valid",
		})
	}

	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if req.Email == "" || req.Password == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "email dan password wajib diisi",
		})
	}

	user, err := repository.FindUserByEmail(c.Request().Context(), h.DB, req.Email)
	if err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			return c.JSON(http.StatusUnauthorized, map[string]string{
				"error": "email atau password salah",
			})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "terjadi kesalahan pada server",
		})
	}

	if !service.CheckPassword(user.PasswordHash, req.Password) {
		return c.JSON(http.StatusUnauthorized, map[string]string{
			"error": "email atau password salah",
		})
	}

	token, err := service.GenerateJWT(user.ID, user.Email, h.JWTSecret)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "gagal membuat sesi login",
		})
	}

	setAuthCookie(c, token)

	return c.JSON(http.StatusOK, map[string]interface{}{"user": user})
}

// GET /api/auth/me (Protected)
func (h *AuthHandler) Me(c echo.Context) error {
	userID, ok := c.Get("user_id").(int64)
	if !ok || userID == 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{
			"error": "unauthorized",
		})
	}

	user, err := repository.FindUserByID(c.Request().Context(), h.DB, userID)
	if err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			return c.JSON(http.StatusNotFound, map[string]string{
				"error": "user tidak ditemukan",
			})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "gagal mengambil profil user",
		})
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"user": user,
	})
}

// POST /api/auth/logout
func (h *AuthHandler) Logout(c echo.Context) error {
	c.SetCookie(&http.Cookie{
		Name:     "token",
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	return c.JSON(http.StatusOK, map[string]string{
		"message": "berhasil logout",
	})
}
