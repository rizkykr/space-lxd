package main

import (
	"encoding/json"
	"io"
	"log"
	"mime"
	"net/http"
	"regexp"
	"time"

	"lxd-manager-dashboard/pkg/auth"
)

func setSessionCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: auth.SessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: r.TLS != nil || r.Header.Get("Origin") == "https://"+r.Host,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !auth.SameOrigin(r) {
		http.Error(w, "Forbidden origin", http.StatusForbidden)
		return
	}
	setSessionCookie(w, r, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func closeOnSessionExpiry(r *http.Request, conn io.Closer) func() {
	claims, ok := auth.ClaimsFrom(r)
	if !ok || claims.ExpiresAt == nil {
		return func() {}
	}
	timer := time.AfterFunc(time.Until(claims.ExpiresAt.Time), func() { _ = conn.Close() })
	return func() { timer.Stop() }
}

var cspDirective = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)

func (s *Server) handleCSPReport(w http.ResponseWriter, r *http.Request) {
	const maxReportBytes = 16 << 10
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType != "application/csp-report" && contentType != "application/reports+json" {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	if s.reportLimiter != nil && !s.reportLimiter.Allow("csp") {
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxReportBytes+1))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if len(body) > maxReportBytes {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}

	directives := make(map[string]struct{})
	if contentType == "application/csp-report" {
		var report struct {
			CSP struct {
				Directive string `json:"effective-directive"`
			} `json:"csp-report"`
		}
		err = json.Unmarshal(body, &report)
		if cspDirective.MatchString(report.CSP.Directive) {
			directives[report.CSP.Directive] = struct{}{}
		}
	} else {
		var reports []struct {
			Type string
			Body struct{ EffectiveDirective string }
		}
		err = json.Unmarshal(body, &reports)
		for _, report := range reports {
			if report.Type == "csp-violation" && cspDirective.MatchString(report.Body.EffectiveDirective) {
				directives[report.Body.EffectiveDirective] = struct{}{}
				if len(directives) == 8 {
					break
				}
			}
		}
	}
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	for directive := range directives {
		log.Printf("Browser CSP violation: %s", directive)
	}
	w.WriteHeader(http.StatusNoContent)
}
