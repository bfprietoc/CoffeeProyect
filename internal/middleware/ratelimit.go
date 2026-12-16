package middleware

import (
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RateLimit limita los POST por IP en una ventana fija (protección contra
// brute-force en los endpoints de auth). In-memory por proceso: suficiente
// para el deploy de una instancia; un deploy multi-instancia necesitaría
// Redis. Solo se confía de X-Forwarded-For porque la api solo es alcanzable
// desde Caddy (red interna del compose).
func RateLimit(max int, window time.Duration) func(http.Handler) http.Handler {
	type bucket struct {
		count int
		reset time.Time
	}
	var mu sync.Mutex
	buckets := map[string]*bucket{}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				next.ServeHTTP(w, r)
				return
			}
			ip := clientIP(r)
			now := time.Now()

			mu.Lock()
			if len(buckets) > 1000 { // sweep para no crecer sin fin
				for k, b := range buckets {
					if now.After(b.reset) {
						delete(buckets, k)
					}
				}
			}
			b, ok := buckets[ip]
			if !ok || now.After(b.reset) {
				buckets[ip] = &bucket{count: 1, reset: now.Add(window)}
				mu.Unlock()
				next.ServeHTTP(w, r)
				return
			}
			b.count++
			over := b.count > max
			reset := b.reset
			mu.Unlock()

			if over {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Retry-After", strconv.Itoa(int(time.Until(reset).Seconds())+1))
				w.WriteHeader(http.StatusTooManyRequests)
				json.NewEncoder(w).Encode(map[string]string{
					"error": "demasiados intentos, intenta de nuevo en un momento",
					"code":  "RATE_LIMITED",
				})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// clientIP usa el primer salto de X-Forwarded-For (lo pone Caddy) o el
// remote address como respaldo.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if first, _, ok := strings.Cut(xff, ","); ok || first != "" {
			return strings.TrimSpace(first)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}