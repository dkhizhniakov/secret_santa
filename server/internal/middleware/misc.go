package middleware

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// redactedParams are query parameters whose values must never reach logs.
var redactedParams = map[string]bool{
	"token": true, "code": true, "state": true, "access_token": true, "id_token": true,
}

// RedactQuery returns the raw query with sensitive parameter values replaced by REDACTED.
func RedactQuery(raw string) string {
	if raw == "" {
		return ""
	}
	parts := strings.Split(raw, "&")
	for i, p := range parts {
		k, _, _ := strings.Cut(p, "=")
		if dk, err := url.QueryUnescape(k); err == nil {
			k = dk
		}
		if redactedParams[strings.ToLower(k)] {
			parts[i] = k + "=REDACTED"
		}
	}
	return strings.Join(parts, "&")
}

// Logger is a request logger that redacts sensitive query parameters and uses the real client IP.
func Logger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		q := RedactQuery(c.Request.URL.RawQuery)
		c.Next()
		if q != "" {
			path = path + "?" + q
		}
		log.Print(fmt.Sprintf("[API] %3d | %13v | %15s | %-7s %s",
			c.Writer.Status(), time.Since(start).Truncate(time.Microsecond), ClientIP(c), c.Request.Method, path))
	}
}

// SecurityHeaders adds basic security headers; /api responses are never cached.
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(c.Request.URL.Path, "/api") {
			h.Set("Cache-Control", "no-store")
		}
		c.Next()
	}
}

// MaxBody limits request body size for all requests (uploads set their own, larger limit).
func MaxBody(limit int64, skipPrefix string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if skipPrefix != "" && strings.HasPrefix(c.Request.URL.Path, skipPrefix) {
			c.Next()
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}
