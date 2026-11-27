package auth

import (
	"context"
	"net/http"
	"strings"
)

// publicPrefixes are routes reachable without a JWT (bootstrap, agents, joins).
// Keep this list explicit; do not blanket-prefix /api/auth/*.
var publicPrefixes = []string{
	"/api/auth/status",    // first-run + status
	"/api/auth/setup",     // first admin creation (itself rejects if already set up)
	"/api/auth/login",     // login
	"/api/nodes/register", // agent self-registration (gated by join token + secret check)
	"/join.sh",
	"/downloads/",
	"/download/",
	"/ws/agent", // agent control channel (auth via per-node secret token)
}

func isPublicPath(path string) bool {
	for _, p := range publicPrefixes {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
		// allow exact prefix entries ending with '/' (e.g. /downloads/)
		if strings.HasSuffix(p, "/") && strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// JWTMiddleware protects the REST /api/* endpoints and the dashboard/terminal
// WebSockets. REST tokens come from the `Authorization: Bearer` header, while
// WebSocket clients pass their token as a `?token=` query parameter.
// `revoked`, if non-nil, can reject a token (e.g. token version mismatch).
func JWTMiddleware(secret string, next http.Handler, revoked func(*Claims) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		// Static assets & SPA shell are served by the catch-all "/" handler.
		if !strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/ws/") {
			next.ServeHTTP(w, r)
			return
		}

		if isPublicPath(path) {
			next.ServeHTTP(w, r)
			return
		}

		token := ""
		if strings.HasPrefix(path, "/ws/") {
			token = r.URL.Query().Get("token")
		} else {
			h := r.Header.Get("Authorization")
			if strings.HasPrefix(h, "Bearer ") {
				token = strings.TrimPrefix(h, "Bearer ")
			}
		}

		if token == "" {
			writeUnauthorized(w)
			return
		}
		claims, err := ValidateToken(token, secret)
		if err != nil {
			writeUnauthorized(w)
			return
		}
		// Only admins exist; require the role explicitly.
		if claims.Role != "admin" {
			writeUnauthorized(w)
			return
		}
		if revoked != nil && revoked(claims) {
			writeUnauthorized(w)
			return
		}

		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), claimsContextKey{}, claims)))
	})
}

func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
}

type claimsContextKey struct{}

// ClaimsFrom returns the authenticated claims attached by JWTMiddleware.
func ClaimsFrom(r *http.Request) (*Claims, bool) {
	c, ok := r.Context().Value(claimsContextKey{}).(*Claims)
	return c, ok
}
