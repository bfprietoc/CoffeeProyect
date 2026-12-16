package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}

func post(ip string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
	r.RemoteAddr = ip
	return r
}

func TestRateLimit_blocksAfterMax(t *testing.T) {
	h := RateLimit(3, time.Minute)(okHandler())

	for i := 0; i < 3; i++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, post("1.2.3.4:1234"))
		if w.Code != http.StatusOK {
			t.Fatalf("request %d: expected 200, got %d", i, w.Code)
		}
	}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, post("1.2.3.4:1234"))
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after max, got %d", w.Code)
	}
	if w.Header().Get("Retry-After") == "" {
		t.Error("expected Retry-After header on 429")
	}

	// Otra IP no se ve afectada.
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, post("5.6.7.8:1234"))
	if w2.Code != http.StatusOK {
		t.Fatalf("other IP blocked: %d", w2.Code)
	}

	// GET no se limita.
	g := httptest.NewRequest(http.MethodGet, "/auth/login", nil)
	g.RemoteAddr = "1.2.3.4:1234"
	w3 := httptest.NewRecorder()
	h.ServeHTTP(w3, g)
	if w3.Code != http.StatusOK {
		t.Fatalf("GET should not be limited: %d", w3.Code)
	}
}

func TestRateLimit_windowResets(t *testing.T) {
	h := RateLimit(1, 50*time.Millisecond)(okHandler())

	if w := httptest.NewRecorder(); true {
		h.ServeHTTP(w, post("1.2.3.4:1234"))
		if w.Code != http.StatusOK {
			t.Fatalf("first: %d", w.Code)
		}
	}
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, post("1.2.3.4:1234"))
	if w2.Code != http.StatusTooManyRequests {
		t.Fatalf("second should be 429, got %d", w2.Code)
	}

	time.Sleep(80 * time.Millisecond)
	w3 := httptest.NewRecorder()
	h.ServeHTTP(w3, post("1.2.3.4:1234"))
	if w3.Code != http.StatusOK {
		t.Fatalf("after window reset: %d", w3.Code)
	}
}

func TestClientIP_prefersFirstXForwardedForHop(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set("X-Forwarded-For", "9.9.9.9, 1.1.1.1")
	r.RemoteAddr = "172.17.0.1:1234"
	if got := clientIP(r); got != "9.9.9.9" {
		t.Fatalf("expected 9.9.9.9, got %s", got)
	}

	r2 := httptest.NewRequest(http.MethodPost, "/", nil)
	r2.RemoteAddr = "172.17.0.2:4321"
	if got := clientIP(r2); got != "172.17.0.2" {
		t.Fatalf("expected 172.17.0.2, got %s", got)
	}
}