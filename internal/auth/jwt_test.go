package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSignAndValidate(t *testing.T) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwt := &JWT{privateKey: privateKey, publicKey: &privateKey.PublicKey}
	token, want, err := jwt.Sign("user-123", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	got, err := jwt.Validate(token)
	if err != nil {
		t.Fatal(err)
	}
	if got.UserID != want.UserID || got.JTI != want.JTI {
		t.Fatalf("claims mismatch: got %+v, want %+v", got, want)
	}
}

func TestValidateRejectsTamperedToken(t *testing.T) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwt := &JWT{privateKey: privateKey, publicKey: &privateKey.PublicKey}
	token, _, err := jwt.Sign("user-123", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jwt.Validate(token + "tampered"); err == nil {
		t.Fatal("expected tampered token to be rejected")
	}
}

func TestLoadRejectsMismatchedKeyPair(t *testing.T) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	privatePath := filepath.Join(t.TempDir(), "private.pem")
	publicPath := filepath.Join(filepath.Dir(privatePath), "public.pem")
	privatePEM := pem.EncodeToMemory(&pem.Block{
		Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(privateKey),
	})
	publicPEM := pem.EncodeToMemory(&pem.Block{
		Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&otherKey.PublicKey),
	})
	if err := os.WriteFile(privatePath, privatePEM, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(publicPath, publicPEM, 0600); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(privatePath, publicPath); err == nil {
		t.Fatal("expected mismatched RSA keys to be rejected")
	}
}
//
