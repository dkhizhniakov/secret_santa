package config

import (
	"encoding/base64"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

const goodSecret = "0123456789abcdef0123456789abcdef0123"

// runFatal re-executes the test binary running only the named helper test with the given env.
// It returns whether the child exited non-zero and its combined output.
func runFatal(t *testing.T, helper string, env ...string) (failed bool, out string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^"+helper+"$")
	cmd.Env = append(os.Environ(), "CONFIG_TEST_CHILD=1")
	cmd.Env = append(cmd.Env, env...)
	b, err := cmd.CombinedOutput()
	return err != nil, string(b)
}

// ---- child helpers (only act when CONFIG_TEST_CHILD=1) ----

func TestHelperLoad(t *testing.T) {
	if os.Getenv("CONFIG_TEST_CHILD") != "1" {
		t.Skip("subprocess helper")
	}
	Load()
}

func clearEnv(t *testing.T) {
	for _, k := range []string{"ENV", "JWT_SECRET", "ENCRYPTION_KEY", "CORS_ORIGINS", "BASE_URL", "SERVER_URL", "PORT", "VK_CLIENT_ID"} {
		t.Setenv(k, "")
	}
}

func TestProductionFailFast(t *testing.T) {
	validKey := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	cases := []struct {
		name     string
		env      []string
		wantFail bool
		wantMsg  string
	}{
		{"missing JWT secret", []string{"ENV=production", "ENCRYPTION_KEY=" + validKey}, true, "JWT_SECRET"},
		{"default JWT secret", []string{"ENV=production", "JWT_SECRET=" + devJWTSecret, "ENCRYPTION_KEY=" + validKey}, true, "JWT_SECRET"},
		{"short JWT secret", []string{"ENV=production", "JWT_SECRET=short", "ENCRYPTION_KEY=" + validKey}, true, "32 bytes"},
		{"31 byte JWT secret", []string{"ENV=production", "JWT_SECRET=" + strings.Repeat("a", 31), "ENCRYPTION_KEY=" + validKey}, true, "32 bytes"},
		{"missing encryption key", []string{"ENV=production", "JWT_SECRET=" + goodSecret}, true, "ENCRYPTION_KEY"},
		{"default encryption key", []string{"ENV=production", "JWT_SECRET=" + goodSecret, "ENCRYPTION_KEY=" + devEncryptionKey}, true, "ENCRYPTION_KEY"},
		{"bad key length", []string{"ENV=production", "JWT_SECRET=" + goodSecret, "ENCRYPTION_KEY=" + base64.StdEncoding.EncodeToString([]byte("short"))}, true, "32 bytes"},
		{"valid production", []string{"ENV=production", "JWT_SECRET=" + goodSecret, "ENCRYPTION_KEY=" + validKey}, false, ""},
		{"32 byte JWT secret ok", []string{"ENV=production", "JWT_SECRET=" + strings.Repeat("a", 32), "ENCRYPTION_KEY=" + validKey}, false, ""},
		{"development with explicit key", []string{"ENV=development", "ENCRYPTION_KEY=" + validKey}, false, ""},
		{"unset env with explicit key", []string{"ENCRYPTION_KEY=" + validKey}, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// children inherit the environment; blank everything they might read first
			env := []string{"ENV=", "JWT_SECRET=", "ENCRYPTION_KEY="}
			env = append(env, tc.env...) // later entries win for exec (last duplicate used)
			failed, out := runFatal(t, "TestHelperLoad", env...)
			if failed != tc.wantFail {
				t.Fatalf("failed=%v want %v\n%s", failed, tc.wantFail, out)
			}
			if tc.wantMsg != "" && !strings.Contains(out, tc.wantMsg) {
				t.Fatalf("output lacks %q:\n%s", tc.wantMsg, out)
			}
			// secret values must never be printed
			for _, e := range tc.env {
				if strings.HasPrefix(e, "JWT_SECRET=") && len(e) > len("JWT_SECRET=")+3 {
					if strings.Contains(out, strings.TrimPrefix(e, "JWT_SECRET=")) {
						t.Fatalf("secret leaked in output:\n%s", out)
					}
				}
			}
		})
	}
}

func TestLoadDefaultsAndParsing(t *testing.T) {
	clearEnv(t)
	t.Setenv("ENCRYPTION_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	t.Setenv("CORS_ORIGINS", " https://a.example/ , ,http://b.example ")
	t.Setenv("PORT", "9999")
	cfg := Load()
	if cfg.Env != "development" || cfg.Port != "9999" {
		t.Fatalf("env/port: %+v", cfg)
	}
	if !reflect.DeepEqual(cfg.CorsOrigins, []string{"https://a.example/", "http://b.example"}) {
		t.Fatalf("cors: %#v", cfg.CorsOrigins)
	}
	if len(cfg.EncryptionKey) != 32 {
		t.Fatalf("key len %d", len(cfg.EncryptionKey))
	}
	if cfg.JWTSecret != devJWTSecret || cfg.BaseURL != "http://localhost:3000" || cfg.ServerURL != "http://localhost:8080" {
		t.Fatalf("defaults: %+v", cfg)
	}
	if cfg.VKClientID != defaultVKClient {
		t.Fatalf("vk default %q", cfg.VKClientID)
	}
}

func TestSplitOrigins(t *testing.T) {
	if got := splitOrigins(""); len(got) != 0 {
		t.Fatalf("%#v", got)
	}
	if got := splitOrigins("a,b"); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("%#v", got)
	}
}

func TestDecodeEncryptionKeyRawFallback(t *testing.T) {
	raw := strings.Repeat("!", 32) // not valid base64, exactly 32 raw bytes
	if got := decodeEncryptionKey(raw); string(got) != raw {
		t.Fatalf("raw fallback failed: %q", got)
	}
}

// BUG: devEncryptionKey decodes to 29 bytes, so Load() without ENCRYPTION_KEY aborts even in
// development ("Encryption key must be exactly 32 bytes, got 29 bytes").
func TestDevDefaultEncryptionKeyIsValid(t *testing.T) {
	key, err := base64.StdEncoding.DecodeString(devEncryptionKey)
	if err != nil || len(key) != 32 {
		t.Fatalf("len=%d err=%v", len(key), err)
	}
}
