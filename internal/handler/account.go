package handler

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/repository"
	"github.com/username/engcoach/internal/service"
)

const (
	googleAuthURL     = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenURL    = "https://oauth2.googleapis.com/token"
	googleStateCookie = "google_state"
)

type GoogleOAuth struct {
	ClientID     string
	ClientSecret string
	TokenURL     string // kosong = server Google; diganti hanya dalam uji
}

func (g GoogleOAuth) Enabled() bool { return g.ClientID != "" && g.ClientSecret != "" }

// checkPassword mengembalikan pesan kesalahan, atau "" bila password boleh dipakai.
func checkPassword(pw string) string {
	if len(pw) < 8 {
		return "password minimal harus 8 karakter"
	}
	if len(pw) > 72 { // batas bcrypt
		return "password maksimal 72 karakter"
	}
	return ""
}

// AuthPage merender halaman publik beserta status tombol Google.
func (h *AuthHandler) AuthPage(tpl, title string) echo.HandlerFunc {
	return func(c echo.Context) error {
		return c.Render(http.StatusOK, tpl, map[string]any{"Title": title, "Google": h.Google.Enabled()})
	}
}

// POST /api/auth/forgot
func (h *AuthHandler) Forgot(c echo.Context) error {
	var req authRequest
	if err := c.Bind(&req); err != nil || strings.TrimSpace(req.Email) == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "email wajib diisi"})
	}
	if h.Mailer == nil && !h.Dev {
		return c.JSON(http.StatusServiceUnavailable, map[string]string{"error": "Pengiriman email belum diaktifkan. Hubungi pengelola app."})
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if h.Mailer == nil && isLocalRequest(c.Request()) {
		// Tanpa email, orang di depan laptop ini langsung diarahkan ke halaman password baru.
		token, err := repository.CreateResetToken(c.Request().Context(), h.DB, email)
		if err != nil {
			log.Printf("[auth] %v", err)
			return c.JSON(http.StatusInternalServerError, map[string]string{"error": "gagal membuat tautan reset"})
		}
		if token == "" {
			return c.JSON(http.StatusNotFound, map[string]string{"error": "Email ini belum terdaftar, atau baru saja diminta. Periksa ejaannya atau tunggu satu menit."})
		}
		return c.JSON(http.StatusOK, map[string]string{"reset": "/reset#" + token})
	}
	// Di latar belakang, supaya lama respons tidak membocorkan apakah email terdaftar.
	go h.sendReset(email)
	return c.JSON(http.StatusOK, map[string]bool{"ok": true, "emailed": h.Mailer != nil})
}

// isLocalRequest: browser berjalan di komputer yang sama dengan server, tanpa perantara proxy.
// Memakai RemoteAddr, bukan header, karena header bisa dipalsukan.
func isLocalRequest(r *http.Request) bool {
	for _, k := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Real-Ip"} {
		if r.Header.Get(k) != "" {
			return false
		}
	}
	addr, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !addr.Addr().Unmap().IsLoopback() {
		return false
	}
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	return host == "localhost" || host == "127.0.0.1" || host == "[::1]" || host == "::1"
}

func (h *AuthHandler) sendReset(email string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	token, err := repository.CreateResetToken(ctx, h.DB, email)
	if err != nil {
		log.Printf("[auth] %v", err)
		return
	}
	if token == "" {
		return
	}
	// Token ada di fragmen (#) supaya tidak ikut tercatat di log server.
	link := h.AppURL + "/reset#" + token
	if h.Mailer == nil {
		log.Printf("[dev] SMTP belum diatur. Tautan reset password: %s", link)
		return
	}
	body := fmt.Sprintf("Halo,\n\nBuka tautan ini untuk membuat password EngCoach yang baru:\n%s\n\nTautan berlaku %d menit dan hanya bisa dipakai sekali. Kalau kamu tidak memintanya, abaikan email ini.\n",
		link, int(repository.ResetTokenTTL.Minutes()))
	if err := h.Mailer.Send(email, "Buat password baru EngCoach", body); err != nil {
		log.Printf("[auth] %v", err)
	}
}

// POST /api/auth/reset
func (h *AuthHandler) Reset(c echo.Context) error {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "format request tidak valid"})
	}
	if msg := checkPassword(req.Password); msg != "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": msg})
	}
	hash, err := service.HashPassword(req.Password)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "gagal memproses password"})
	}
	email, err := repository.ResetPassword(c.Request().Context(), h.DB, req.Token, hash)
	if errors.Is(err, repository.ErrResetTokenInvalid) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Tautan sudah dipakai atau kedaluwarsa. Minta tautan baru."})
	}
	if err != nil {
		log.Printf("[auth] reset password: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "gagal menyimpan password baru"})
	}
	return c.JSON(http.StatusOK, map[string]string{"email": email})
}

func (h *AuthHandler) googleRedirectURI() string { return h.AppURL + "/auth/google/callback" }

// GET /auth/google
func (h *AuthHandler) GoogleStart(c echo.Context) error {
	if !h.Google.Enabled() {
		return c.Redirect(http.StatusFound, "/login?google=off")
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	state := base64.RawURLEncoding.EncodeToString(raw)
	c.SetCookie(&http.Cookie{
		Name: googleStateCookie, Value: state, Path: "/auth/google", MaxAge: 600,
		HttpOnly: true, Secure: isSecureCookie(c), SameSite: http.SameSiteLaxMode,
	})
	return c.Redirect(http.StatusFound, googleAuthURL+"?"+url.Values{
		"client_id":     {h.Google.ClientID},
		"redirect_uri":  {h.googleRedirectURI()},
		"response_type": {"code"},
		"scope":         {"openid email profile"},
		"state":         {state},
		"prompt":        {"select_account"},
	}.Encode())
}

// GET /auth/google/callback
func (h *AuthHandler) GoogleCallback(c echo.Context) error {
	cookie, err := c.Cookie(googleStateCookie)
	c.SetCookie(&http.Cookie{Name: googleStateCookie, Path: "/auth/google", MaxAge: -1, HttpOnly: true})
	if c.QueryParam("error") != "" {
		return c.Redirect(http.StatusFound, "/login?google=cancelled")
	}
	if err != nil || cookie.Value == "" || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(c.QueryParam("state"))) != 1 {
		return c.Redirect(http.StatusFound, "/login?google=failed")
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), 15*time.Second)
	defer cancel()
	identity, err := h.exchangeGoogleCode(ctx, c.QueryParam("code"))
	if err != nil {
		log.Printf("[auth] google: %v", err)
		return c.Redirect(http.StatusFound, "/login?google=failed")
	}
	userID, passwordCleared, err := repository.FindOrCreateGoogleUser(ctx, h.DB, identity)
	if errors.Is(err, repository.ErrGoogleLinkForbidden) {
		return c.Redirect(http.StatusFound, "/login?google=password")
	}
	if err != nil {
		log.Printf("[auth] google: %v", err)
		return c.Redirect(http.StatusFound, "/login?google=failed")
	}
	token, err := service.GenerateJWT(userID, identity.Email, h.JWTSecret)
	if err != nil {
		return c.Redirect(http.StatusFound, "/login?google=failed")
	}
	setAuthCookie(c, token)
	if passwordCleared {
		return c.Redirect(http.StatusFound, "/dashboard?google=linked")
	}
	return c.Redirect(http.StatusFound, "/dashboard")
}

func (h *AuthHandler) exchangeGoogleCode(ctx context.Context, code string) (repository.GoogleIdentity, error) {
	var none repository.GoogleIdentity
	endpoint := h.Google.TokenURL
	if endpoint == "" {
		endpoint = googleTokenURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(url.Values{
		"code":          {code},
		"client_id":     {h.Google.ClientID},
		"client_secret": {h.Google.ClientSecret},
		"redirect_uri":  {h.googleRedirectURI()},
		"grant_type":    {"authorization_code"},
	}.Encode()))
	if err != nil {
		return none, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return none, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return none, err
	}
	var out struct {
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
		Desc    string `json:"error_description"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.IDToken == "" {
		return none, fmt.Errorf("penukaran kode ditolak (%d): %s %s", resp.StatusCode, out.Error, out.Desc)
	}
	return parseGoogleIDToken(out.IDToken, h.Google.ClientID)
}

type googleClaims struct {
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	HostedDomain  string `json:"hd"`
	jwt.RegisteredClaims
}

// parseGoogleIDToken hanya untuk token yang diambil langsung dari Google lewat TLS;
// karena itu tanda tangannya tidak perlu diperiksa ulang, tetapi isinya tetap.
func parseGoogleIDToken(idToken, clientID string) (repository.GoogleIdentity, error) {
	var none repository.GoogleIdentity
	var claims googleClaims
	if _, _, err := jwt.NewParser().ParseUnverified(idToken, &claims); err != nil {
		return none, fmt.Errorf("id_token rusak: %w", err)
	}
	if claims.Issuer != "https://accounts.google.com" && claims.Issuer != "accounts.google.com" {
		return none, errors.New("penerbit id_token salah")
	}
	if len(claims.Audience) != 1 || claims.Audience[0] != clientID {
		return none, errors.New("id_token bukan untuk app ini")
	}
	if claims.ExpiresAt == nil || time.Now().After(claims.ExpiresAt.Time) {
		return none, errors.New("id_token kedaluwarsa")
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	if claims.Subject == "" || email == "" || !claims.EmailVerified {
		return none, errors.New("email Google belum terverifikasi")
	}
	return repository.GoogleIdentity{
		Sub: claims.Subject, Email: email, Name: claims.Name,
		Authoritative: strings.HasSuffix(email, "@gmail.com") || claims.HostedDomain != "",
	}, nil
}
