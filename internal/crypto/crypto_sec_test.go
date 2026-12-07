package crypto

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	key, err := LoadOrCreateKey("", filepath.Join(t.TempDir(), "master.key"))
	if err != nil {
		t.Fatalf("LoadOrCreateKey: %v", err)
	}
	box, err := NewBox(key)
	if err != nil {
		t.Fatalf("NewBox: %v", err)
	}

	secret := "S3nh@SuperSecreta!#2026"
	enc, err := box.Encrypt(secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if enc == secret {
		t.Fatal("ciphertext must not equal plaintext")
	}

	dec, err := box.Decrypt(enc)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if dec != secret {
		t.Fatalf("got %q, want %q", dec, secret)
	}
}

func TestTamperedCiphertextRejected(t *testing.T) {
	key, err := LoadOrCreateKey("", filepath.Join(t.TempDir(), "master.key"))
	if err != nil {
		t.Fatalf("LoadOrCreateKey: %v", err)
	}
	box, _ := NewBox(key)
	enc, _ := box.Encrypt("secret")

	// Flip last character to tamper authentication tag.
	tampered := enc[:len(enc)-1] + "A"
	if tampered == enc {
		tampered = enc[:len(enc)-1] + "B"
	}
	if _, err := box.Decrypt(tampered); err == nil {
		t.Fatal("expected tampered ciphertext to fail authentication")
	}
}

func TestMasterKeyFilePermissions(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nested", "master.key")
	k1, err := LoadOrCreateKey("", p)
	if err != nil {
		t.Fatalf("LoadOrCreateKey create: %v", err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if mode := info.Mode().Perm(); mode&0o077 != 0 {
		t.Fatalf("master.key permissions too broad: %o", mode)
	}
	k2, err := LoadOrCreateKey("", p)
	if err != nil {
		t.Fatalf("LoadOrCreateKey reload: %v", err)
	}
	if string(k1) != string(k2) {
		t.Fatal("reloaded key differs from created key")
	}
}
