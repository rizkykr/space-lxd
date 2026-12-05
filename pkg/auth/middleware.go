package auth

import (
	"context"
	"net/http"
	"strings"
)

// publicPrefixes are routes reachable without a JWT (bootstrap, agents, joins).
// Keep this list explicit; do not blanket-prefix /api/auth/*.
var publicPrefixes = []string{
	"/api/auth/status", // first-run + status
	"/api/auth/setup",  // first admin creation (itself rejects if already set up)
	"/api/auth/login",  // login
	"/api/auth/logout",
	"/api/csp-report",
	"/api/nodes/register", // agent self-registration (gated by join token + secret check)
	"/join.sh",
	"/upgrade-agent.sh", // fixed root helper installed by worker join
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

const SessionCookie = "space_lxd_session"

func SameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	return origin == "https://"+r.Host || (r.TLS == nil && origin == "http://"+r.Host)
}

func BrowserSession(r *http.Request, secret string, revoked func(*Claims) bool) *Claims {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "cross-site", "same-site":
		return nil
	}
	if r.Header.Get("Origin") != "" && !SameOrigin(r) {
		return nil
	}
	cookie, err := r.Cookie(SessionCookie)
	if err != nil {
		return nil
	}
	return adminClaims(cookie.Value, secret, revoked)
}

func adminClaims(token, secret string, revoked func(*Claims) bool) *Claims {
	claims, err := ValidateToken(token, secret)
	if err != nil || claims.Role != "admin" || (revoked != nil && revoked(claims)) {
		return nil
	}
	return claims
}

// JWTMiddleware accepts explicit Bearer credentials and same-origin browser sessions.
func JWTMiddleware(secret string, next http.Handler, revoked func(*Claims) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		isWS := strings.HasPrefix(path, "/ws/")
		if (!strings.HasPrefix(path, "/api/") && !isWS) || isPublicPath(path) {
			next.ServeHTTP(w, r)
			return
		}

		var claims *Claims
		if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			claims = adminClaims(token, secret, revoked)
		} else {
			claims = BrowserSession(r, secret, revoked)
			if claims != nil && (isWS || (r.Method != http.MethodGet && r.Method != http.MethodHead)) && !SameOrigin(r) {
				http.Error(w, "Forbidden origin", http.StatusForbidden)
				return
			}
		}
		if claims == nil {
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
