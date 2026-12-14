package middleware

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRedactQuery(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"a=1&b=2", "a=1&b=2"},
		{"token=SECRET", "token=REDACTED"},
		{"code=abc&state=xyz&redirect=%2Ffoo", "code=REDACTED&state=REDACTED&redirect=%2Ffoo"},
		{"TOKEN=SECRET", "TOKEN=REDACTED"},
		{"access_token=a&id_token=b", "access_token=REDACTED&id_token=REDACTED"},
		{"%74oken=SECRET", "token=REDACTED"}, // percent-encoded key
		{"token", "token=REDACTED"},          // key without value
		{"token=a=b&x=1", "token=REDACTED&x=1"},
		{"mytoken=keep", "mytoken=keep"},
	}
	for _, tc := range cases {
		if got := RedactQuery(tc.in); got != tc.want {
			t.Errorf("RedactQuery(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLogger_RedactsSecrets(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	oldFlags := log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	defer func() { log.SetOutput(old); log.SetFlags(oldFlags) }()

	r := gin.New()
	r.Use(Logger())
	r.GET("/api/auth/callback", func(c *gin.Context) { c.String(200, "ok") })
	req := httptest.NewRequest(http.MethodGet, "/api/auth/callback?token=JWTSECRET&code=OAUTHCODE&state=STATESECRET&x=1", nil)
	req.Header.Set("CloudFront-Viewer-Address", "203.0.113.5:99")
	r.ServeHTTP(httptest.NewRecorder(), req)

	out := buf.String()
	for _, s := range []string{"JWTSECRET", "OAUTHCODE", "STATESECRET"} {
		if strings.Contains(out, s) {
			t.Fatalf("log leaks %s: %s", s, out)
		}
	}
	if !strings.Contains(out, "token=REDACTED") || !strings.Contains(out, "x=1") || !strings.Contains(out, "203.0.113.5") {
		t.Fatalf("unexpected log line: %s", out)
	}
}

func TestSecurityHeaders(t *testing.T) {
	r := gin.New()
	r.Use(SecurityHeaders())
	r.GET("/api/x", func(c *gin.Context) { c.String(200, "") })
	r.GET("/static", func(c *gin.Context) { c.String(200, "") })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/x", nil))
	h := w.Header()
	if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" ||
		h.Get("Referrer-Policy") != "no-referrer" || h.Get("Cache-Control") != "no-store" {
		t.Fatalf("api headers: %v", h)
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/static", nil))
	if w.Header().Get("Cache-Control") != "" || w.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("non-api headers: %v", w.Header())
	}
}

func TestMaxBody(t *testing.T) {
	r := gin.New()
	r.Use(MaxBody(10, "/api/upload/"))
	read := func(c *gin.Context) {
		if _, err := io.ReadAll(c.Request.Body); err != nil {
			c.String(http.StatusRequestEntityTooLarge, "too big")
			return
		}
		c.String(200, "ok")
	}
	r.POST("/api/x", read)
	r.POST("/api/upload/avatar", read)

	do := func(path string, n int) int {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(strings.Repeat("a", n))))
		return w.Code
	}
	if do("/api/x", 10) != 200 {
		t.Fatal("exact limit should pass")
	}
	if do("/api/x", 11) != http.StatusRequestEntityTooLarge {
		t.Fatal("over limit should fail")
	}
	if do("/api/upload/avatar", 1000) != 200 {
		t.Fatal("upload prefix must be exempt")
	}
}
