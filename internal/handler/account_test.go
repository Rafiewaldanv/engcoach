package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/repository"
	"github.com/username/engcoach/internal/service"
)

func idToken(t *testing.T, change func(jwt.MapClaims)) string {
	t.Helper()
	claims := jwt.MapClaims{
		"iss": "https://accounts.google.com", "aud": "app", "sub": "g-1", "email": "Rina@gmail.com",
		"email_verified": true, "name": "Rina", "exp": time.Now().Add(time.Hour).Unix(),
	}
	if change != nil {
		change(claims)
	}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestParseGoogleIDToken(t *testing.T) {
	g, err := parseGoogleIDToken(idToken(t, nil), "app")
	if err != nil || g.Email != "rina@gmail.com" || !g.Authoritative {
		t.Fatalf("dapat %+v, %v", g, err)
	}
	bad := map[string]func(jwt.MapClaims){
		"app lain":                func(c jwt.MapClaims) { c["aud"] = "lain" },
		"penerbit palsu":          func(c jwt.MapClaims) { c["iss"] = "https://jahat.test" },
		"kedaluwarsa":             func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Minute).Unix() },
		"tanpa exp":               func(c jwt.MapClaims) { delete(c, "exp") },
		"email tak terverifikasi": func(c jwt.MapClaims) { c["email_verified"] = false },
	}
	for name, change := range bad {
		if _, err := parseGoogleIDToken(idToken(t, change), "app"); err == nil {
			t.Errorf("%s harus ditolak", name)
		}
	}
	g, _ = parseGoogleIDToken(idToken(t, func(c jwt.MapClaims) { c["email"] = "a@perusahaan.test" }), "app")
	if g.Authoritative {
		t.Error("email di luar Google tidak boleh otomatis disambungkan")
	}
}

func TestIsLocalRequest(t *testing.T) {
	cases := []struct {
		remote, host, forwarded string
		want                    bool
	}{
		{"127.0.0.1:5000", "localhost:8090", "", true},
		{"[::1]:5000", "localhost:8090", "", true},
		{"192.168.1.9:5000", "localhost:8090", "", false},
		{"127.0.0.1:5000", "app.contoh.test", "", false},
		{"127.0.0.1:5000", "localhost:8090", "203.0.113.7", false},
	}
	for _, tc := range cases {
		r := httptest.NewRequest(http.MethodPost, "/api/auth/forgot", nil)
		r.RemoteAddr, r.Host = tc.remote, tc.host
		if tc.forwarded != "" {
			r.Header.Set("X-Forwarded-For", tc.forwarded)
		}
		if got := isLocalRequest(r); got != tc.want {
			t.Errorf("%+v: dapat %v", tc, got)
		}
	}
}

// Butuh database kosong khusus uji: TEST_DATABASE_URL=postgres://.../engcoach_test
func TestAccountAccess(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL tidak diisi")
	}
	ctx := context.Background()
	db, err := repository.NewPool(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := repository.RunMigrations(ctx, db, "../../migrations"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM users WHERE email LIKE '%@uji.test' OR email = 'rina@gmail.com'`); err != nil {
		t.Fatal(err)
	}

	// Reset: sekali pakai, sesi lama mati, permintaan beruntun ditahan.
	u, err := repository.CreateUser(ctx, db, "budi@uji.test", "lama")
	if err != nil {
		t.Fatal(err)
	}
	token, err := repository.CreateResetToken(ctx, db, u.Email)
	if err != nil || token == "" {
		t.Fatalf("token=%q err=%v", token, err)
	}
	if again, _ := repository.CreateResetToken(ctx, db, u.Email); again != "" {
		t.Error("permintaan kedua dalam semenit harus ditahan")
	}
	if none, err := repository.CreateResetToken(ctx, db, "tidak-ada@uji.test"); none != "" || err != nil {
		t.Errorf("email asing: %q %v", none, err)
	}
	if email, err := repository.ResetPassword(ctx, db, token, "baru"); err != nil || email != u.Email {
		t.Fatalf("reset: %q %v", email, err)
	}
	if _, err := repository.ResetPassword(ctx, db, token, "lagi"); err != repository.ErrResetTokenInvalid {
		t.Errorf("token kedua kali: %v", err)
	}
	if ok, _ := repository.SessionValid(ctx, db, u.ID, time.Now().Add(-time.Hour)); ok {
		t.Error("sesi sebelum reset harus mati")
	}
	if ok, _ := repository.SessionValid(ctx, db, u.ID, time.Now()); !ok {
		t.Error("sesi sesudah reset harus hidup")
	}
	if _, err := db.Exec(ctx, `INSERT INTO password_resets VALUES (sha256('basi'), $1, NOW() - INTERVAL '1 second')`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.ResetPassword(ctx, db, "basi", "x"); err != repository.ErrResetTokenInvalid {
		t.Errorf("token basi: %v", err)
	}

	// Google: alur penuh dengan server token tiruan.
	var claims func(jwt.MapClaims)
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("code") != "kode" || r.FormValue("client_secret") != "rahasia" || r.FormValue("redirect_uri") != "http://app.test/auth/google/callback" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": idToken(t, claims)})
	}))
	defer google.Close()
	h := &AuthHandler{DB: db, JWTSecret: strings.Repeat("k", 32), AppURL: "http://app.test",
		Google: GoogleOAuth{ClientID: "app", ClientSecret: "rahasia", TokenURL: google.URL}}
	login := func(forgeState bool) (string, string) {
		e := echo.New()
		rec := httptest.NewRecorder()
		if err := h.GoogleStart(e.NewContext(httptest.NewRequest(http.MethodGet, "/auth/google", nil), rec)); err != nil {
			t.Fatal(err)
		}
		loc, _ := url.Parse(rec.Header().Get("Location"))
		state := loc.Query().Get("state")
		if forgeState {
			state = "palsu"
		}
		req := httptest.NewRequest(http.MethodGet, "/auth/google/callback?code=kode&state="+state, nil)
		req.AddCookie(rec.Result().Cookies()[0])
		rec = httptest.NewRecorder()
		if err := h.GoogleCallback(e.NewContext(req, rec)); err != nil {
			t.Fatal(err)
		}
		for _, ck := range rec.Result().Cookies() {
			if ck.Name == "token" {
				return rec.Header().Get("Location"), ck.Value
			}
		}
		return rec.Header().Get("Location"), ""
	}

	if loc, tok := login(true); loc != "/login?google=failed" || tok != "" {
		t.Errorf("state palsu: %s", loc)
	}
	// Orang lain lebih dulu mendaftarkan email Rina dengan password.
	squat, err := repository.CreateUser(ctx, db, "rina@gmail.com", "password-penyusup")
	if err != nil {
		t.Fatal(err)
	}
	loc, tok := login(false)
	id, _, err := service.ParseJWT(tok, h.JWTSecret)
	if loc != "/dashboard?google=linked" || err != nil || id != squat.ID {
		t.Fatalf("sambung: %s id=%d %v", loc, id, err)
	}
	if got, _ := repository.FindUserByEmail(ctx, db, "rina@gmail.com"); got.PasswordHash != "" {
		t.Error("password sebelum tersambung harus dimatikan")
	}
	if loc, tok := login(false); loc != "/dashboard" || tok == "" {
		t.Errorf("masuk kedua: %s", loc)
	}
	claims = func(c jwt.MapClaims) { c["sub"], c["email"] = "g-2", "budi@uji.test" }
	if loc, tok := login(false); loc != "/login?google=password" || tok != "" {
		t.Errorf("email bukan milik Google: %s", loc)
	}
	claims = func(c jwt.MapClaims) { c["sub"], c["email"] = "g-3", "baru@uji.test" }
	if loc, tok := login(false); loc != "/dashboard" || tok == "" {
		t.Errorf("akun baru: %s", loc)
	}
}
