package handlers

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"sync"
	"testing"

	"secret-santa/internal/config"
	"secret-santa/internal/storage"

	"github.com/gin-gonic/gin"
)

// ---- fixtures ----

func pngBytes() []byte {
	var b bytes.Buffer
	b.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	chunk := func(typ string, data []byte) {
		binary.Write(&b, binary.BigEndian, uint32(len(data)))
		b.WriteString(typ)
		b.Write(data)
		c := crc32.NewIEEE()
		c.Write([]byte(typ))
		c.Write(data)
		binary.Write(&b, binary.BigEndian, c.Sum32())
	}
	chunk("IHDR", []byte{0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0})
	chunk("IEND", nil)
	return b.Bytes()
}

var (
	jpegBytes = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0}, make([]byte, 64)...)
	gifBytes  = append([]byte("GIF89a"), make([]byte, 32)...)
	webpBytes = append(append([]byte("RIFF"), 0x24, 0, 0, 0), append([]byte("WEBPVP8 "), make([]byte, 32)...)...)
)

type fakeS3 struct {
	mu   sync.Mutex
	reqs []fakeS3Req
	srv  *httptest.Server
	fail bool
}
type fakeS3Req struct {
	method, path, contentType string
	body                      []byte
}

func newFakeS3(t *testing.T) *fakeS3 {
	f := &fakeS3{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.reqs = append(f.reqs, fakeS3Req{r.Method, r.URL.Path, r.Header.Get("Content-Type"), b})
		fail := f.fail
		f.mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("ETag", `"x"`)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// uploadHandler builds a Handler whose S3 client talks to the fake server (via AWS_ENDPOINT_URL_S3).
func uploadHandler(t *testing.T, f *fakeS3) *Handler {
	t.Helper()
	t.Setenv("AWS_ENDPOINT_URL_S3", f.srv.URL)
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	s3, err := storage.NewS3Storage("AKIATEST", "secret", "eu-south-2", "bkt")
	if err != nil {
		t.Fatal(err)
	}
	return &Handler{cfg: &config.Config{}, storage: s3}
}

func multipartBody(t *testing.T, field, filename, partCT string, data []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	hdr := textproto.MIMEHeader{}
	hdr.Set("Content-Disposition", `form-data; name="`+field+`"; filename="`+filename+`"`)
	hdr.Set("Content-Type", partCT)
	pw, err := mw.CreatePart(hdr)
	if err != nil {
		t.Fatal(err)
	}
	pw.Write(data)
	mw.Close()
	return &buf, mw.FormDataContentType()
}

func doUpload(h *Handler, body io.Reader, ct string) *httptest.ResponseRecorder {
	r := gin.New()
	r.POST("/up", h.UploadAvatar)
	req := httptest.NewRequest(http.MethodPost, "/up", body)
	req.Header.Set("Content-Type", ct)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestUploadAvatar_RejectsNonImages(t *testing.T) {
	f := newFakeS3(t)
	h := uploadHandler(t, f)

	svg := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`)
	cases := map[string][]byte{
		"html":                      []byte("<!DOCTYPE html><html><script>alert(1)</script></html>"),
		"html no doctype":           []byte("<script>alert(1)</script>"),
		"svg":                       svg,
		"svg bare":                  []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`),
		"pdf":                       []byte("%PDF-1.7\n1 0 obj\n"),
		"plain text":                []byte("hello world"),
		"empty":                     {},
		"exe":                       append([]byte("MZ"), make([]byte, 100)...),
		"zip":                       append([]byte("PK\x03\x04"), make([]byte, 100)...),
		"bmp":                       append([]byte("BM"), make([]byte, 100)...),
		"json":                      []byte(`{"a":1}`),
		"leading html in png-named": append([]byte("  \n<html>"), pngBytes()...),
	}
	for name, data := range cases {
		for _, ct := range []string{"image/png", "image/jpeg", "image/svg+xml", "application/octet-stream"} {
			t.Run(name+"/"+ct, func(t *testing.T) {
				body, mct := multipartBody(t, "avatar", "evil.png", ct, data)
				w := doUpload(h, body, mct)
				if w.Code != http.StatusBadRequest {
					t.Fatalf("got %d: %s", w.Code, w.Body.String())
				}
			})
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reqs) != 0 {
		t.Fatalf("storage was reached for rejected files: %d requests", len(f.reqs))
	}
}

func TestUploadAvatar_MissingField(t *testing.T) {
	h := &Handler{cfg: &config.Config{}} // storage is never reached
	body, ct := multipartBody(t, "wrongfield", "a.png", "image/png", pngBytes())
	if w := doUpload(h, body, ct); w.Code != http.StatusBadRequest {
		t.Fatalf("got %d", w.Code)
	}
	if w := doUpload(h, strings.NewReader("not multipart"), "text/plain"); w.Code != http.StatusBadRequest {
		t.Fatalf("got %d", w.Code)
	}
}

func TestUploadAvatar_AcceptsImages(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		ct   string
		ext  string
	}{
		{"png", pngBytes(), "image/png", ".png"},
		{"jpeg", jpegBytes, "image/jpeg", ".jpg"},
		{"webp", webpBytes, "image/webp", ".webp"},
		{"gif", gifBytes, "image/gif", ".gif"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeS3(t)
			h := uploadHandler(t, f)
			// client lies about filename and content type; detection must win
			body, mct := multipartBody(t, "avatar", "photo.html", "text/html", tc.data)
			w := doUpload(h, body, mct)
			if w.Code != http.StatusOK {
				t.Fatalf("got %d: %s", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), "https://bkt.s3.eu-south-2.amazonaws.com/avatars/") ||
				!strings.Contains(w.Body.String(), tc.ext) {
				t.Fatalf("unexpected body %s", w.Body.String())
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.reqs) != 1 {
				t.Fatalf("expected 1 S3 request, got %d", len(f.reqs))
			}
			r := f.reqs[0]
			if r.method != http.MethodPut || r.contentType != tc.ct || !strings.HasSuffix(r.path, tc.ext) {
				t.Fatalf("S3 request %+v", r)
			}
			if !bytes.Contains(r.body, tc.data) {
				t.Fatalf("uploaded body does not contain original bytes (len %d vs %d)", len(r.body), len(tc.data))
			}
		})
	}
}

func TestUploadAvatar_Sizes(t *testing.T) {
	f := newFakeS3(t)
	h := uploadHandler(t, f)

	t.Run("exactly 5MB ok", func(t *testing.T) {
		data := append(append([]byte{}, pngBytes()...), make([]byte, maxAvatarSize-len(pngBytes()))...)
		body, ct := multipartBody(t, "avatar", "a.png", "image/png", data)
		if w := doUpload(h, body, ct); w.Code != http.StatusOK {
			t.Fatalf("got %d: %s", w.Code, w.Body.String())
		}
	})
	t.Run("5MB+1 rejected", func(t *testing.T) {
		data := append(append([]byte{}, pngBytes()...), make([]byte, maxAvatarSize+1-len(pngBytes()))...)
		body, ct := multipartBody(t, "avatar", "a.png", "image/png", data)
		if w := doUpload(h, body, ct); w.Code != http.StatusBadRequest {
			t.Fatalf("got %d", w.Code)
		}
	})
	t.Run("body above overall limit rejected", func(t *testing.T) {
		data := append(append([]byte{}, pngBytes()...), make([]byte, 7*1024*1024)...)
		body, ct := multipartBody(t, "avatar", "a.png", "image/png", data)
		if w := doUpload(h, body, ct); w.Code != http.StatusBadRequest {
			t.Fatalf("got %d", w.Code)
		}
	})
}

func TestUploadAvatar_StorageFailure(t *testing.T) {
	f := newFakeS3(t)
	f.fail = true
	h := uploadHandler(t, f)
	body, ct := multipartBody(t, "avatar", "a.png", "image/png", pngBytes())
	w := doUpload(h, body, ct)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("got %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "amazonaws") || strings.Contains(strings.ToLower(w.Body.String()), "s3") {
		t.Fatalf("internal details leaked: %s", w.Body.String())
	}
}
