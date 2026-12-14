package middleware

import (
	"log"
	"net"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

// ClientIP returns the real client address. The origin nginx sets X-Viewer-IP to the LAST
// element of X-Forwarded-For, which is the viewer IP appended by CloudFront (viewer-supplied
// entries come before it; nginx's proxy_set_header overrides any client-sent X-Viewer-IP).
// If absent or invalid we try CloudFront-Viewer-Address ("ip:port", IPv6 possible as
// "2001:db8::1:443"; NOTE: the managed AllViewerExceptHostHeader origin request policy does
// NOT forward it, it is only a fallback), then gin's c.ClientIP(). The API port is published
// on 127.0.0.1 only (inside Docker the peer is the bridge gateway, not loopback), so only
// nginx can reach it and the headers are trusted.
func ClientIP(c *gin.Context) string {
	if ip := parseViewerIP(c.GetHeader("X-Viewer-IP")); ip != "" {
		return ip
	}
	if v := c.GetHeader("CloudFront-Viewer-Address"); v != "" {
		if ip := parseViewerAddress(v); ip != "" {
			return ip
		}
	}
	// In production every request goes CloudFront -> nginx, so missing headers mean all
	// clients behind the docker bridge peer IP would share one rate-limit bucket.
	if gin.Mode() == gin.ReleaseMode {
		missingHeaderWarn.Do(func() {
			log.Printf("WARNING: neither X-Viewer-IP nor CloudFront-Viewer-Address is present; rate limiting falls back to the peer IP and may group all clients together")
		})
	}
	return c.ClientIP()
}

// parseViewerIP validates a bare IP (no port); surrounding whitespace and brackets are stripped.
func parseViewerIP(v string) string {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
		v = v[1 : len(v)-1]
	}
	if ip := net.ParseIP(v); ip != nil {
		return ip.String()
	}
	return ""
}

// rateLimitKey maps a client IP to its rate-limit bucket: IPv6 addresses are grouped by /64
// (a single subscriber typically controls a whole /64), IPv4 is used as is.
func rateLimitKey(ipStr string) string {
	ip := net.ParseIP(ipStr)
	if ip == nil || ip.To4() != nil {
		return ipStr
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

var missingHeaderWarn sync.Once

// parseViewerAddress extracts the IP from "ip:port". The format is always "<ip>:<port>", so
// the port is split off at the LAST colon first ("2001:db8::1:443" -> "2001:db8::1");
// "[::1]:443" is handled as well. The host part must be a valid IP.
func parseViewerAddress(v string) string {
	v = strings.TrimSpace(v)
	i := strings.LastIndex(v, ":")
	if i <= 0 {
		return ""
	}
	host := v[:i]
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	return ""
}
