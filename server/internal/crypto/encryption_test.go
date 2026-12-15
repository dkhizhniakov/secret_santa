package crypto

import (
	"bytes"
	"testing"
)

func TestEncryptDecrypt(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	for _, msg := range []string{"", "hello", "привет 🎅", string(bytes.Repeat([]byte("a"), 10000))} {
		enc, err := Encrypt(msg, key)
		if err != nil {
			t.Fatal(err)
		}
		if msg != "" && enc == msg {
			t.Fatal("not encrypted")
		}
		dec, err := Decrypt(enc, key)
		if err != nil || dec != msg {
			t.Fatalf("roundtrip failed: %v", err)
		}
	}
	a, _ := Encrypt("same", key)
	b, _ := Encrypt("same", key)
	if a == b {
		t.Fatal("nonce reuse: identical ciphertexts")
	}
	if _, err := Decrypt(a, bytes.Repeat([]byte{8}, 32)); err == nil {
		t.Fatal("wrong key must fail")
	}
	if _, err := Encrypt("x", []byte("short")); err == nil {
		t.Fatal("short key must fail")
	}
	if _, err := Decrypt("!!notbase64", key); err == nil {
		t.Fatal("garbage must fail")
	}
}
