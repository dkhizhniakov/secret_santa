package handlers

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"secret-santa/internal/config"

	"github.com/gin-gonic/gin"
)

func init() { gin.SetMode(gin.TestMode) }

func TestSanitizeRedirect(t *testing.T) {
	long := "/" + strings.Repeat("a", 1024) // 1025 bytes
	cases := []struct {
		name, in, want string
	}{
		{"empty stays empty", "", ""},
		{"root", "/", "/"},
		{"simple path", "/raffles/123", "/raffles/123"},
		{"query string", "/raffles/123?tab=chat&x=1", "/raffles/123?tab=chat&x=1"},
		{"fragment", "/raffles/1#top", "/raffles/1#top"},
		{"encoded query value kept", "/join?next=%2Fa", "/join?next=%2Fa"},
		{"protocol relative", "//evil.com", "/"},
		{"triple slash", "///evil.com", "/"},
		{"slash backslash", `/\evil.com`, "/"},
		{"backslash slash", `\/evil.com`, "/"},
		{"double backslash", `\\evil.com`, "/"},
		{"backslash inside path", `/foo\bar`, "/"},
		{"absolute https", "https://evil.com", "/"},
		{"absolute http with path", "http://evil.com/x", "/"},
		{"javascript scheme", "javascript:alert(1)", "/"},
		{"data scheme", "data:text/html,<script>", "/"},
		{"leading space", " /foo", "/"},
		{"tab after slash", "/\tevil.com", "/"},
		{"newline in path", "/foo\nbar", "/"},
		{"CR in path", "/foo\rbar", "/"},
		{"leading tab", "\t//evil.com", "/"},
		{"NUL byte", "/foo\x00bar", "/"},
		{"DEL char", "/foo\x7fbar", "/"},
		{"no leading slash", "raffles/1", "/"},
		{"too long", long, "/"},
		{"pipe rejected", "/a|b", "/"},
		{"exactly 1024", long[:1024], long[:1024]},
		// The server only inspects the raw string; percent-escapes are NOT decoded here. The result
		// is later put into a query parameter (url.QueryEscape) on BaseURL and re-validated by the
		// SPA's safeRedirect, which rejects /%2f and /%5c. Documented as current behaviour.
		{"encoded double slash passes through (client re-validates)", "/%2f%2fevil", "/%2f%2fevil"},
		{"encoded backslash passes through (client re-validates)", "/%5cevil", "/%5cevil"},
		{"invalid url escape", "/%zz", "/"},
		{"scheme-like segment after slash", "/javascript:alert(1)", "/javascript:alert(1)"},
		{"unicode path", "/раффл/1", "/раффл/1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sanitizeRedirect(tc.in); got != tc.want {
				t.Fatalf("sanitizeRedirect(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// Whatever the server lets through must never be protocol-relative or scheme-bearing.
func TestSanitizeRedirect_NeverAbsolute(t *testing.T) {
	inputs := []string{"//a", `/\a`, "https://a", "/a", "/", "//", "/ /", "/‮evil", "/?a=//b", "/#//b", "/%2f%2f", "/..//a"}
	for _, in := range inputs {
		out := sanitizeRedirect(in)
		if out == "" {
			continue
		}
		if !strings.HasPrefix(out, "/") || strings.HasPrefix(out, "//") || strings.HasPrefix(out, `/\`) {
			t.Fatalf("unsafe output %q for input %q", out, in)
		}
	}
}

// ---- Telegram ----

const testBotToken = "123456:TEST-bot-token"

func telegramHash(token string, d TelegramAuthData) string {
	m := map[string]string{
		"id":         fmt.Sprint(d.ID),
		"first_name": d.FirstName,
		"auth_date":  fmt.Sprint(d.AuthDate),
	}
	if d.LastName != "" {
		m["last_name"] = d.LastName
	}
	if d.Username != "" {
		m["username"] = d.Username
	}
	if d.PhotoURL != "" {
		m["photo_url"] = d.PhotoURL
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + m[k]
	}
	sk := sha256.Sum256([]byte(token))
	mac := hmac.New(sha256.New, sk[:])
	mac.Write([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(mac.Sum(nil))
}

func tgHandler(token string) *Handler {
	return &Handler{cfg: &config.Config{TelegramBotToken: token, JWTSecret: "x"}}
}

func signedTG(authDate int64) TelegramAuthData {
	d := TelegramAuthData{ID: 42, FirstName: "Ann", LastName: "Lee", Username: "ann", PhotoURL: "https://t.me/i/u.jpg", AuthDate: authDate}
	d.Hash = telegramHash(testBotToken, d)
	return d
}

func TestVerifyTelegramAuth(t *testing.T) {
	h := tgHandler(testBotToken)
	now := time.Now().Unix()

	t.Run("valid", func(t *testing.T) {
		if !h.verifyTelegramAuth(signedTG(now)) {
			t.Fatal("valid signature rejected")
		}
	})
	t.Run("known vector", func(t *testing.T) {
		d := TelegramAuthData{ID: 1, FirstName: "A", AuthDate: 1700000000}
		sk := sha256.Sum256([]byte("tok"))
		mac := hmac.New(sha256.New, sk[:])
		mac.Write([]byte("auth_date=1700000000\nfirst_name=A\nid=1"))
		d.Hash = hex.EncodeToString(mac.Sum(nil))
		if !tgHandler("tok").verifyTelegramAuth(d) {
			t.Fatal("known vector rejected")
		}
	})
	t.Run("tampered fields", func(t *testing.T) {
		for name, mut := range map[string]func(*TelegramAuthData){
			"id":         func(d *TelegramAuthData) { d.ID++ },
			"first_name": func(d *TelegramAuthData) { d.FirstName = "Mallory" },
			"last_name":  func(d *TelegramAuthData) { d.LastName = "x" },
			"username":   func(d *TelegramAuthData) { d.Username = "admin" },
			"photo":      func(d *TelegramAuthData) { d.PhotoURL = "https://evil/x.png" },
			"auth_date":  func(d *TelegramAuthData) { d.AuthDate++ },
		} {
			d := signedTG(now)
			mut(&d)
			if h.verifyTelegramAuth(d) {
				t.Fatalf("tampered %s accepted", name)
			}
		}
	})
	t.Run("wrong token", func(t *testing.T) {
		if tgHandler("other").verifyTelegramAuth(signedTG(now)) {
			t.Fatal("signature accepted under another token")
		}
	})
	t.Run("empty bot token always rejects", func(t *testing.T) {
		d := TelegramAuthData{ID: 1, FirstName: "A", AuthDate: now}
		d.Hash = telegramHash("", d)
		if tgHandler("").verifyTelegramAuth(d) {
			t.Fatal("must reject when bot token is not configured")
		}
	})
	t.Run("malformed hash", func(t *testing.T) {
		for _, bad := range []string{"", "zz", "abc", strings.Repeat("0", 64), strings.Repeat("g", 64)} {
			d := signedTG(now)
			d.Hash = bad
			if h.verifyTelegramAuth(d) {
				t.Fatalf("hash %q accepted", bad)
			}
		}
	})
	t.Run("truncated hash rejected", func(t *testing.T) {
		d := signedTG(now)
		d.Hash = d.Hash[:32]
		if h.verifyTelegramAuth(d) {
			t.Fatal("truncated hash accepted")
		}
	})
}

func postTelegram(h *Handler, body []byte) *httptest.ResponseRecorder {
	r := gin.New()
	r.POST("/tg", h.TelegramLogin)
	req := httptest.NewRequest(http.MethodPost, "/tg", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestTelegramLogin_AuthDateWindow(t *testing.T) {
	h := tgHandler(testBotToken)
	now := time.Now().Unix()
	enc := func(d TelegramAuthData) []byte { b, _ := json.Marshal(d); return b }

	t.Run("too old", func(t *testing.T) {
		w := postTelegram(h, enc(signedTG(now-86400-120)))
		if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "expired") {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	t.Run("in the future", func(t *testing.T) {
		w := postTelegram(h, enc(signedTG(now+3600)))
		if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "expired") {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	t.Run("bad signature", func(t *testing.T) {
		d := signedTG(now)
		d.Hash = strings.Repeat("0", 64)
		w := postTelegram(h, enc(d))
		if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "signature") {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	})
	t.Run("invalid json", func(t *testing.T) {
		w := postTelegram(h, []byte("{"))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("got %d", w.Code)
		}
	})
}
