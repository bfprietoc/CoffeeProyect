package middleware

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
)

// RequireAdmin validates the X-Api-Key header against the configured API key.
// Comparación en tiempo constante: evita filtrar bytes de la llave por
// timing (side-channel teórico pero gratis de cerrar).
func RequireAdmin(apiKey string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if apiKey == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Api-Key")), []byte(apiKey)) != 1 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				json.NewEncoder(w).Encode(map[string]string{
					"error": "unauthorized", "code": "UNAUTHORIZED",
				})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
