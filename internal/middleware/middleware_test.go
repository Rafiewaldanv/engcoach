package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/service"
)

func TestJWTAuthMissingAndValid(t *testing.T) {
	secret := "unit-test-secret-key-must-be-at-least-32-chars!"
	e := echo.New()

	req := httptest.NewRequest(http.MethodGet, "/api/exam/progress", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.SetPath("/api/exam/progress")

	valid := true
	mw := JWTAuth(secret, func(context.Context, int64, time.Time) (bool, error) { return valid, nil })
	err := mw(func(c echo.Context) error {
		return c.NoContent(http.StatusOK)
	})(c)
	if err != nil {
		t.Fatalf("unexpected middleware error: %v", err)
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when token missing on /api/*, got %d", rec.Code)
	}

	token, err := service.GenerateJWT(42, "student@undip.ac.id", secret)
	if err != nil {
		t.Fatalf("failed generating JWT: %v", err)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/api/exam/progress", nil)
	req2.Header.Set("Authorization", "Bearer "+token)
	rec2 := httptest.NewRecorder()
	c2 := e.NewContext(req2, rec2)
	c2.SetPath("/api/exam/progress")

	var capturedID int64
	err = mw(func(c echo.Context) error {
		capturedID, _ = c.Get("user_id").(int64)
		return c.NoContent(http.StatusOK)
	})(c2)
	if err != nil {
		t.Fatalf("unexpected middleware error with valid token: %v", err)
	}
	if rec2.Code != http.StatusOK || capturedID != 42 {
		t.Fatalf("expected 200 and user_id=42, got status=%d user_id=%d", rec2.Code, capturedID)
	}

	valid = false
	rec3 := httptest.NewRecorder()
	c3 := e.NewContext(req2, rec3)
	c3.SetPath("/api/exam/progress")
	if err := mw(func(c echo.Context) error { return c.NoContent(http.StatusOK) })(c3); err != nil || rec3.Code != http.StatusUnauthorized {
		t.Fatalf("sesi yang dicabut harus 401, dapat %d (%v)", rec3.Code, err)
	}
}

func TestRateLimitEnforcesWindow(t *testing.T) {
	e := echo.New()
	mw := RateLimit(2, time.Minute)
	okHandler := func(c echo.Context) error {
		return c.NoContent(http.StatusOK)
	}

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
		rec := httptest.NewRecorder()
		if err := mw(okHandler)(e.NewContext(req, rec)); err != nil {
			t.Fatalf("request %d failed: %v", i+1, err)
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d expected 200, got %d", i+1, rec.Code)
		}
	}

	req3 := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	rec3 := httptest.NewRecorder()
	if err := mw(okHandler)(e.NewContext(req3, rec3)); err != nil {
		t.Fatalf("request 3 failed: %v", err)
	}
	if rec3.Code != http.StatusTooManyRequests {
		t.Fatalf("request 3 expected 429, got %d", rec3.Code)
	}
	if rec3.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429 response")
	}
}

func TestSecurityHeadersApplied(t *testing.T) {
	e := echo.New()
	mw := SecurityHeaders()
	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	rec := httptest.NewRecorder()

	err := mw(func(c echo.Context) error {
		return c.NoContent(http.StatusOK)
	})(e.NewContext(req, rec))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing X-Content-Type-Options: nosniff")
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("missing X-Frame-Options: DENY")
	}
}
