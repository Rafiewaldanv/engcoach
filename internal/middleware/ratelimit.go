package middleware

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
)

type rateBucket struct {
	timestamps []time.Time
}

// RateLimit membatasi jumlah request per IP + path dalam rentang waktu window.
func RateLimit(maxRequests int, window time.Duration) echo.MiddlewareFunc {
	var (
		mu      sync.Mutex
		buckets = make(map[string]*rateBucket)
		lastGC  = time.Now()
	)

	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			now := time.Now()
			cutoff := now.Add(-window)
			key := c.RealIP() + "|" + c.Path()

			mu.Lock()
			if now.Sub(lastGC) > 5*time.Minute {
				for k, b := range buckets {
					if len(b.timestamps) == 0 || b.timestamps[len(b.timestamps)-1].Before(cutoff) {
						delete(buckets, k)
					}
				}
				lastGC = now
			}

			b, ok := buckets[key]
			if !ok {
				b = &rateBucket{}
				buckets[key] = b
			}

			valid := b.timestamps[:0]
			for _, ts := range b.timestamps {
				if ts.After(cutoff) {
					valid = append(valid, ts)
				}
			}
			b.timestamps = valid

			if len(b.timestamps) >= maxRequests {
				retryAfter := int(window.Seconds())
				if len(b.timestamps) > 0 {
					rem := int(b.timestamps[0].Add(window).Sub(now).Seconds()) + 1
					if rem > 0 {
						retryAfter = rem
					}
				}
				mu.Unlock()
				c.Response().Header().Set("Retry-After", strconv.Itoa(retryAfter))
				return c.JSON(http.StatusTooManyRequests, map[string]string{
					"error": "terlalu banyak permintaan, silakan tunggu sebentar sebelum mencoba lagi",
				})
			}

			b.timestamps = append(b.timestamps, now)
			mu.Unlock()

			return next(c)
		}
	}
}
