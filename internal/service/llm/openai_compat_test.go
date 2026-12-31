package llm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDailyLimitFailsFastWithoutProviderDetails(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Retry-After", "864")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"organization org_rahasia"}}`))
	}))
	defer srv.Close()

	_, err := NewOpenAICompat("k", srv.URL, "m", "s").Chat(context.Background(), nil)
	var limited *RateLimitError
	if !errors.As(err, &limited) || limited.Wait < 14*time.Minute || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
	if strings.Contains(err.Error(), "org_") || !strings.Contains(err.Error(), "15 menit") {
		t.Fatalf("pesan: %q", err)
	}
}

func TestShortLimitRetriesOnce(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls++; calls == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer srv.Close()

	out, err := NewOpenAICompat("k", srv.URL, "m", "s").Chat(context.Background(), nil)
	if err != nil || out != "ok" || calls != 2 {
		t.Fatalf("out=%q err=%v calls=%d", out, err, calls)
	}
}
