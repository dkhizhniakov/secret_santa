package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// main() is exercised end-to-end by re-executing the test binary as the server (the health handler is
// a closure inside main, so it cannot be called directly). Needs TEST_DATABASE_URL.

func TestHelperServer(t *testing.T) {
	if os.Getenv("API_TEST_CHILD") != "1" {
		t.Skip("subprocess helper")
	}
	main()
}

func freePort(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, p, _ := net.SplitHostPort(l.Addr().String())
	return p
}

func get(t *testing.T, url string, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestServer_HealthAndMiddlewareEndToEnd(t *testing.T) {
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping")
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	pw, _ := u.User.Password()

	gdb, err := gorm.Open(postgres.Open(base), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	admin, _ := gdb.DB()
	defer admin.Close()
	dbName := fmt.Sprintf("ss_health_%d", time.Now().UnixNano())
	if _, err := admin.Exec("CREATE DATABASE " + dbName); err != nil {
		t.Fatalf("create db: %v", err)
	}
	defer admin.Exec("DROP DATABASE IF EXISTS " + dbName + " WITH (FORCE)")

	port := freePort(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperServer$")
	cmd.Env = append(os.Environ(),
		"API_TEST_CHILD=1", "ENV=development", "PORT="+port,
		"DB_HOST="+u.Hostname(), "DB_PORT="+orDefault(u.Port(), "5432"), "DB_USER="+u.User.Username(), "DB_PASSWORD="+pw, "DB_NAME="+dbName,
		"JWT_SECRET=integration-test-secret-0123456789abcdef",
		"ENCRYPTION_KEY=MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE=", // 32 bytes
		"AWS_REGION=eu-south-2", "AWS_EC2_METADATA_DISABLED=true", "S3_BUCKET=b",
	)
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()

	root := "http://127.0.0.1:" + port
	deadline := time.Now().Add(20 * time.Second)
	for {
		resp, err := http.Get(root + "/api/health")
		if err == nil {
			resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start:\n%s", out.String())
		}
		time.Sleep(100 * time.Millisecond)
	}

	t.Run("health ok with DB", func(t *testing.T) {
		for _, p := range []string{"/health", "/api/health"} {
			resp, body := get(t, root+p, nil)
			if resp.StatusCode != 200 || !strings.Contains(body, `"ok"`) {
				t.Fatalf("%s: %d %s", p, resp.StatusCode, body)
			}
		}
	})

	t.Run("security headers", func(t *testing.T) {
		resp, _ := get(t, root+"/api/health", nil)
		if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("X-Frame-Options") != "DENY" ||
			resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("headers: %v", resp.Header)
		}
	})

	t.Run("protected routes need auth", func(t *testing.T) {
		for _, p := range []string{"/api/raffles", "/api/profile", "/api/auth/me"} {
			if resp, _ := get(t, root+p, nil); resp.StatusCode != 401 {
				t.Fatalf("%s: %d", p, resp.StatusCode)
			}
		}
	})

	t.Run("CORS only for configured origin", func(t *testing.T) {
		resp, _ := get(t, root+"/api/health", map[string]string{"Origin": "http://localhost:3000"})
		if resp.Header.Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
			t.Fatalf("allowed origin missing ACAO: %v", resp.Header)
		}
		resp, _ = get(t, root+"/api/health", map[string]string{"Origin": "https://evil.example"})
		if resp.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("evil origin got ACAO: %v", resp.Header)
		}
	})

	t.Run("auth endpoints are rate limited per client IP", func(t *testing.T) {
		limited := false
		// /api/auth/google uses authLimit(10/min, burst 20)
		for i := 0; i < 40; i++ {
			c := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			req, _ := http.NewRequest("GET", root+"/api/auth/google", nil)
			req.Header.Set("CloudFront-Viewer-Address", "198.51.100.78:6000")
			resp, err := c.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode == 429 {
				limited = true
				if resp.Header.Get("Retry-After") == "" {
					t.Fatal("missing Retry-After")
				}
				break
			}
		}
		if !limited {
			t.Fatal("never rate limited")
		}
		// other client unaffected
		if resp, _ := get(t, root+"/api/health", map[string]string{"CloudFront-Viewer-Address": "198.51.100.99:1"}); resp.StatusCode != 200 {
			t.Fatalf("other client blocked: %d", resp.StatusCode)
		}
	})

	t.Run("health 503 when DB gone", func(t *testing.T) {
		if _, err := admin.Exec("DROP DATABASE " + dbName + " WITH (FORCE)"); err != nil {
			t.Fatalf("drop db: %v", err)
		}
		deadline := time.Now().Add(10 * time.Second)
		var code int
		var body string
		for time.Now().Before(deadline) {
			var resp *http.Response
			resp, body = get(t, root+"/api/health", nil)
			code = resp.StatusCode
			if code == 503 {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if code != 503 || !strings.Contains(body, "unavailable") {
			t.Fatalf("got %d %s", code, body)
		}
		if strings.Contains(body, dbName) || strings.Contains(strings.ToLower(body), "password") {
			t.Fatalf("health leaks details: %s", body)
		}
	})
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func TestHealthHandler_UnavailableWhenDBClosed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=127.0.0.1 port=1 user=x dbname=x sslmode=disable connect_timeout=1"}), &gorm.Config{DisableAutomaticPing: true, Logger: logger.Discard})
	if err != nil {
		t.Skipf("cannot build lazy gorm DB: %v", err)
	}
	r := gin.New()
	r.GET("/health", healthHandler(db))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("code=%d body=%s", w.Code, w.Body)
	}
}
