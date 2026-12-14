package middleware

import (
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

func init() { gin.SetMode(gin.TestMode) }

const secret = "0123456789abcdef0123456789abcdef"

func sign(t *testing.T, m jwt.SigningMethod, key any, claims jwt.MapClaims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(m, claims).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestParseToken(t *testing.T) {
	future := time.Now().Add(time.Hour).Unix()
	past := time.Now().Add(-time.Hour).Unix()
	rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)

	t.Run("HS256 valid", func(t *testing.T) {
		c, err := ParseToken(secret, sign(t, jwt.SigningMethodHS256, []byte(secret), jwt.MapClaims{"sub": "u1", "exp": future}))
		if err != nil || c["sub"] != "u1" {
			t.Fatalf("err=%v claims=%v", err, c)
		}
	})
	bad := map[string]string{
		"HS512":         sign(t, jwt.SigningMethodHS512, []byte(secret), jwt.MapClaims{"sub": "u1", "exp": future}),
		"HS384":         sign(t, jwt.SigningMethodHS384, []byte(secret), jwt.MapClaims{"sub": "u1", "exp": future}),
		"RS256":         sign(t, jwt.SigningMethodRS256, rsaKey, jwt.MapClaims{"sub": "u1", "exp": future}),
		"alg none":      sign(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, jwt.MapClaims{"sub": "u1", "exp": future}),
		"missing exp":   sign(t, jwt.SigningMethodHS256, []byte(secret), jwt.MapClaims{"sub": "u1"}),
		"expired":       sign(t, jwt.SigningMethodHS256, []byte(secret), jwt.MapClaims{"sub": "u1", "exp": past}),
		"wrong secret":  sign(t, jwt.SigningMethodHS256, []byte("another-secret-another-secret-00"), jwt.MapClaims{"sub": "u1", "exp": future}),
		"garbage":       "not.a.jwt",
		"empty":         "",
		"nbf in future": sign(t, jwt.SigningMethodHS256, []byte(secret), jwt.MapClaims{"sub": "u1", "exp": future, "nbf": future}),
	}
	for name, tok := range bad {
		t.Run("rejects "+name, func(t *testing.T) {
			if _, err := ParseToken(secret, tok); err == nil {
				t.Fatal("expected error")
			}
		})
	}
	t.Run("tampered payload", func(t *testing.T) {
		tok := sign(t, jwt.SigningMethodHS256, []byte(secret), jwt.MapClaims{"sub": "u1", "exp": future})
		// flip a char in the signature
		b := []byte(tok)
		if b[len(b)-2] == 'A' {
			b[len(b)-2] = 'B'
		} else {
			b[len(b)-2] = 'A'
		}
		if _, err := ParseToken(secret, string(b)); err == nil {
			t.Fatal("expected error")
		}
	})
}

func authRouter() *gin.Engine {
	r := gin.New()
	r.GET("/p", Auth(secret), func(c *gin.Context) {
		c.JSON(200, gin.H{"uid": c.GetString("userID")})
	})
	return r
}

func TestAuthMiddleware(t *testing.T) {
	good := sign(t, jwt.SigningMethodHS256, []byte(secret), jwt.MapClaims{"sub": "abc", "exp": time.Now().Add(time.Hour).Unix()})
	cases := []struct {
		name, header string
		want         int
	}{
		{"no header", "", 401},
		{"wrong scheme", "Basic " + good, 401},
		{"lowercase bearer", "bearer " + good, 401},
		{"no token", "Bearer", 401},
		{"extra parts", "Bearer " + good + " x", 401},
		{"bad token", "Bearer abc.def.ghi", 401},
		{"ok", "Bearer " + good, 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/p", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			w := httptest.NewRecorder()
			authRouter().ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("got %d (%s) want %d", w.Code, w.Body.String(), tc.want)
			}
		})
	}
	t.Run("sets userID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/p", nil)
		req.Header.Set("Authorization", "Bearer "+good)
		w := httptest.NewRecorder()
		authRouter().ServeHTTP(w, req)
		if w.Body.String() != `{"uid":"abc"}` {
			t.Fatalf("body=%s", w.Body.String())
		}
	})
}
