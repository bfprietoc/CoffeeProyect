package middleware

import (
	"net/http"
	"os"
)

// CORS adds Access-Control headers to every response. Set CORS_ORIGIN env to
// allow cross-origin consumers (p. ej. el web de dev en localhost:3000 contra
// la api en :8080). Sin valor, la api es same-origin only y NO envía cabeceras
// CORS (default endurecido: en producción el front y la api comparten origen
// detrás de Caddy, así que no hace falta abrir nada).
func CORS(next http.Handler) http.Handler {
	origin := os.Getenv("CORS_ORIGIN")
	if origin == "" {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Session-ID, X-Api-Key")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
