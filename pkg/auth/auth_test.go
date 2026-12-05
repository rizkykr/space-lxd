package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const testSecret = "0123456789abcdef0123456789abcdef" // 32 bytes

func TestGenerateTokenRoundTrip(t *testing.T) {
	tok, err := GenerateToken(7, "admin", "admin", testSecret, 3)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ValidateToken(tok, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	if c.UserID != 7 || c.Username != "admin" || c.Role != "admin" || c.TokenVersion != 3 {
		t.Fatalf("bad claims %+v", c)
	}
	if c.ExpiresAt == nil {
		t.Fatal("token must carry exp")
	}
}

func TestValidateTokenRejectsWrongSecret(t *testing.T) {
	tok, _ := GenerateToken(1, "a", "admin", testSecret, 0)
	if _, err := ValidateToken(tok, "wrongwrongwrongwrongwrongwrong32"); err == nil {
		t.Fatal("should reject wrong secret")
	}
}

func TestValidateTokenRejectsNoneAlg(t *testing.T) {
	// forged alg=none token
	claims := jwt.MapClaims{"user_id": 1, "username": "x", "role": "admin", "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "tv": 0}
	tok := jwt.NewWithClaims(jwt.SigningMethodNone, claims)
	s, _ := tok.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := ValidateToken(s, testSecret); err == nil {
		t.Fatal("should reject alg=none")
	}
}

func TestValidateTokenRejectsExpired(t *testing.T) {
	claims := Claims{UserID: 1, Username: "x", Role: "admin", RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour))}}
	tok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testSecret))
	if _, err := ValidateToken(tok, testSecret); err == nil {
		t.Fatal("should reject expired")
	}
}

func TestValidateTokenRequiresExp(t *testing.T) {
	claims := jwt.MapClaims{"user_id": 1, "username": "x", "role": "admin"}
	tok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testSecret))
	if _, err := ValidateToken(tok, testSecret); err == nil {
		t.Fatal("should reject missing exp")
	}
}

func TestGenerateRandomTokenUnique(t *testing.T) {
	a := GenerateRandomToken(16)
	b := GenerateRandomToken(16)
	if a == b || len(a) != 32 {
		t.Fatalf("tokens not random/unique: %q %q", a, b)
	}
}

func TestRateLimiter(t *testing.T) {
	l := NewRateLimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		if !l.Allow("k") {
			t.Fatalf("should allow %d", i)
		}
	}
	if l.Allow("k") {
		t.Fatal("should block after max")
	}
	if !l.Allow("other") {
		t.Fatal("other key should be allowed")
	}
}

func TestIsPublicPath(t *testing.T) {
	public := []string{"/api/auth/login", "/api/auth/setup", "/api/auth/status", "/api/nodes/register", "/join.sh", "/upgrade-agent.sh", "/downloads/lxd-manager-agent", "/ws/agent"}
	for _, p := range public {
		if !isPublicPath(p) {
			t.Fatalf("%s should be public", p)
		}
	}
	protected := []string{"/api/auth/change-password", "/api/nodes", "/api/nodes/endpoints", "/api/nodes/join-token", "/api/settings", "/api/system/update", "/ws/dashboard", "/ws/terminal", "/api/ssh-keys"}
	for _, p := range protected {
		if isPublicPath(p) {
			t.Fatalf("%s should NOT be public", p)
		}
	}
	// /api/auth/ prefix no longer blanket-public
	if isPublicPath("/api/auth/change-password") {
		t.Fatal("change-password must require auth")
	}
}

func TestMiddlewareRequiresAdminRole(t *testing.T) {
	tok, _ := GenerateToken(1, "x", "notadmin", testSecret, 0)
	called := false
	h := JWTMiddleware(testSecret, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }), nil)
	req := httptest.NewRequest("GET", "/api/nodes", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || called {
		t.Fatalf("non-admin should be rejected, code=%d called=%v", rec.Code, called)
	}
}

func TestMiddlewareRevokedToken(t *testing.T) {
	tok, _ := GenerateToken(1, "x", "admin", testSecret, 0)
	h := JWTMiddleware(testSecret, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}), func(c *Claims) bool { return true })
	req := httptest.NewRequest("GET", "/api/nodes", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked should be rejected, code=%d", rec.Code)
	}
}
