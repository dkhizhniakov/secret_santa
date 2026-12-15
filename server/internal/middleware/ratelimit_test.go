package middleware

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func limitedRouter(l *IPRateLimiter) *gin.Engine {
	r := gin.New()
	_ = r.SetTrustedProxies(nil)
	r.GET("/", l.Middleware(), func(c *gin.Context) { c.String(200, "ok") })
	return r
}

func hit(r *gin.Engine, ip string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("CloudFront-Viewer-Address", ip+":1111")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRateLimiter_BurstThen429(t *testing.T) {
	r := limitedRouter(NewIPRateLimiter(1, 3)) // 1/min refill: effectively burst only
	for i := 0; i < 3; i++ {
		if w := hit(r, "1.1.1.1"); w.Code != 200 {
			t.Fatalf("req %d: %d", i, w.Code)
		}
	}
	w := hit(r, "1.1.1.1")
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", w.Code)
	}
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("missing Retry-After")
	}
}

func TestRateLimiter_SeparateKeys(t *testing.T) {
	r := limitedRouter(NewIPRateLimiter(1, 1))
	if hit(r, "1.1.1.1").Code != 200 {
		t.Fatal("first ip first req")
	}
	if hit(r, "1.1.1.1").Code != 429 {
		t.Fatal("first ip second req should be limited")
	}
	if hit(r, "2.2.2.2").Code != 200 {
		t.Fatal("other ip must have its own bucket")
	}
}

func TestRateLimiter_SpoofedPortDoesNotSplitBucket(t *testing.T) {
	r := limitedRouter(NewIPRateLimiter(1, 1))
	mk := func(port string) int {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("CloudFront-Viewer-Address", "9.9.9.9:"+port)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	if mk("1") != 200 || mk("2") != 429 {
		t.Fatal("different source ports from same IP must share a bucket")
	}
}

func TestRateLimiter_Cleanup(t *testing.T) {
	l := NewIPRateLimiter(60, 5)
	l.Allow("old")
	l.Allow("fresh")
	l.mu.Lock()
	l.visitors["old"].lastSeen = time.Now().Add(-l.ttl - time.Minute)
	l.mu.Unlock()
	l.cleanup()
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.visitors["old"]; ok {
		t.Fatal("idle visitor not cleaned")
	}
	if _, ok := l.visitors["fresh"]; !ok {
		t.Fatal("fresh visitor removed")
	}
}

func TestRateLimiter_Concurrent(t *testing.T) {
	l := NewIPRateLimiter(600, 50)
	var wg sync.WaitGroup
	var mu sync.Mutex
	allowed := 0
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l.Allow("x") {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	// burst 50 plus a handful of refilled tokens at most
	if allowed < 50 || allowed > 60 {
		t.Fatalf("allowed=%d, expected ~50", allowed)
	}
}

func TestRateLimiter_IPv6SharesBucketPer64(t *testing.T) {
	r := limitedRouter(NewIPRateLimiter(1, 1))
	mk := func(ip string) int {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Viewer-IP", ip)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	if mk("2001:db8:1:2::1") != 200 {
		t.Fatal("first request")
	}
	if mk("2001:db8:1:2:dead:beef:0:9") != 429 {
		t.Fatal("same /64 must share a bucket")
	}
	if mk("2001:db8:1:3::1") != 200 {
		t.Fatal("different /64 must have its own bucket")
	}
}
