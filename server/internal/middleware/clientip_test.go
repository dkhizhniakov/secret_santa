package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestParseViewerAddress(t *testing.T) {
	cases := []struct{ in, want string }{
		{"203.0.113.9:44321", "203.0.113.9"},
		{"203.0.113.9", ""}, // header always carries a port
		{"2001:db8:85a3:1:2:8a2e:370:7334:51000", "2001:db8:85a3:1:2:8a2e:370:7334"}, // 9 groups: unambiguous
		{"[2001:db8::1]:443", "2001:db8::1"},
		{"[::1]:443", "::1"},
		{"2001:db8::1", ""}, // ambiguous without port: rejected, caller falls back
		{"  198.51.100.7:1  ", "198.51.100.7"},
		{"", ""},
		{"garbage", ""},
		{"not-an-ip:443", ""},
		{":443", ""},
		{"999.1.1.1:80", ""},
		{"1.2.3.4:80:90", ""},
		{"<script>:1", ""},
	}
	for _, tc := range cases {
		if got := parseViewerAddress(tc.in); got != tc.want {
			t.Errorf("parseViewerAddress(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// BUG: for a compressed IPv6 address with a trailing port ("2001:db8::1:443", the format the
// function's own doc comment describes) net.ParseIP(v) succeeds on the whole string, so the port is
// treated as part of the address and the last-colon stripping is never reached. The rate limiter key
// then includes the client's source port, letting an IPv6 client evade per-IP limits.
func TestParseViewerAddress_CompressedIPv6WithPort(t *testing.T) {
	if got := parseViewerAddress("2001:db8::1:443"); got != "2001:db8::1" {
		t.Fatalf("got %q", got)
	}
	if got := clientIPVia("2001:db8::7:443", "10.0.0.1:1234"); got != "2001:db8::7" {
		t.Fatalf("got %q", got)
	}
}

func clientIPVia(header, remote string) string {
	var got string
	r := gin.New()
	_ = r.SetTrustedProxies(nil)
	r.GET("/", func(c *gin.Context) { got = ClientIP(c) })
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = remote
	if header != "" {
		req.Header.Set("CloudFront-Viewer-Address", header)
	}
	r.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

func TestClientIP(t *testing.T) {
	if got := clientIPVia("203.0.113.9:5555", "10.0.0.1:1234"); got != "203.0.113.9" {
		t.Fatalf("header ipv4: %q", got)
	}
	if got := clientIPVia("[2001:db8::7]:443", "10.0.0.1:1234"); got != "2001:db8::7" {
		t.Fatalf("header ipv6: %q", got)
	}
	if got := clientIPVia("garbage", "10.0.0.1:1234"); got != "10.0.0.1" {
		t.Fatalf("garbage should fall back to peer: %q", got)
	}
	if got := clientIPVia("", "10.0.0.1:1234"); got != "10.0.0.1" {
		t.Fatalf("no header should fall back to peer: %q", got)
	}
}

func clientIPHeaders(h map[string]string, remote string) string {
	var got string
	r := gin.New()
	_ = r.SetTrustedProxies(nil)
	r.GET("/", func(c *gin.Context) { got = ClientIP(c) })
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = remote
	for k, v := range h {
		req.Header.Set(k, v)
	}
	r.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

func TestClientIP_XViewerIP(t *testing.T) {
	peer := "10.0.0.1:1234"
	cases := []struct {
		name string
		h    map[string]string
		want string
	}{
		{"ipv4", map[string]string{"X-Viewer-IP": "203.0.113.9"}, "203.0.113.9"},
		{"ipv6", map[string]string{"X-Viewer-IP": "2001:db8::1"}, "2001:db8::1"},
		{"brackets and spaces", map[string]string{"X-Viewer-IP": " [2001:db8::1] "}, "2001:db8::1"},
		{"preferred over CF header", map[string]string{"X-Viewer-IP": "203.0.113.9", "CloudFront-Viewer-Address": "198.51.100.7:1"}, "203.0.113.9"},
		{"invalid falls to CF header", map[string]string{"X-Viewer-IP": "garbage", "CloudFront-Viewer-Address": "198.51.100.7:1"}, "198.51.100.7"},
		{"port rejected falls to peer", map[string]string{"X-Viewer-IP": "1.2.3.4:80"}, "10.0.0.1"},
		{"none", nil, "10.0.0.1"},
	}
	for _, tc := range cases {
		if got := clientIPHeaders(tc.h, peer); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestRateLimitKey(t *testing.T) {
	cases := []struct{ in, want string }{
		{"203.0.113.9", "203.0.113.9"},
		{"2001:db8:1:2:aaaa:bbbb:cccc:dddd", "2001:db8:1:2::/64"},
		{"2001:db8:1:2::1", "2001:db8:1:2::/64"},
		{"garbage", "garbage"},
	}
	for _, tc := range cases {
		if got := rateLimitKey(tc.in); got != tc.want {
			t.Errorf("rateLimitKey(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
