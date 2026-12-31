package auth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Claims struct {
	UserID string `json:"userID"`
	JTI    string `json:"jti"`
	Expiry int64  `json:"exp"`
}

type JWT struct {
	privateKey *rsa.PrivateKey
	publicKey  *rsa.PublicKey
}

func Load(privatePath, publicPath string) (*JWT, error) {
	privatePEM, err := os.ReadFile(privatePath)
	if err != nil {
		return nil, fmt.Errorf("read JWT private key: %w", err)
	}
	publicPEM, err := os.ReadFile(publicPath)
	if err != nil {
		return nil, fmt.Errorf("read JWT public key: %w", err)
	}
	privateBlock, _ := pem.Decode(privatePEM)
	publicBlock, _ := pem.Decode(publicPEM)
	if privateBlock == nil || publicBlock == nil {
		return nil, errors.New("invalid PEM-encoded JWT key")
	}

	var privateKey *rsa.PrivateKey
	if parsed, parseErr := x509.ParsePKCS8PrivateKey(privateBlock.Bytes); parseErr == nil {
		var ok bool
		privateKey, ok = parsed.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("JWT private key is not RSA")
		}
	} else {
		privateKey, err = x509.ParsePKCS1PrivateKey(privateBlock.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse JWT private key: %w", err)
		}
	}

	var publicKey *rsa.PublicKey
	if parsed, parseErr := x509.ParsePKIXPublicKey(publicBlock.Bytes); parseErr == nil {
		var ok bool
		publicKey, ok = parsed.(*rsa.PublicKey)
		if !ok {
			return nil, errors.New("JWT public key is not RSA")
		}
	} else {
		publicKey, err = x509.ParsePKCS1PublicKey(publicBlock.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse JWT public key: %w", err)
		}
	}
	if privateKey.PublicKey.E != publicKey.E || privateKey.PublicKey.N.Cmp(publicKey.N) != 0 {
		return nil, errors.New("JWT public key does not match private key")
	}
	return &JWT{privateKey: privateKey, publicKey: publicKey}, nil
}

func (j *JWT) Sign(userID string, lifetime time.Duration) (string, Claims, error) {
	claims := Claims{UserID: userID, JTI: uuid.NewString(), Expiry: time.Now().Add(lifetime).Unix()}
	header, err := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	if err != nil {
		return "", Claims{}, err
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", Claims{}, err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, j.privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", Claims{}, err
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature), claims, nil
}

func (j *JWT) Validate(token string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, errors.New("invalid JWT format")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Claims{}, errors.New("invalid JWT header")
	}
	var header struct {
		Algorithm string `json:"alg"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil || header.Algorithm != "RS256" {
		return Claims{}, errors.New("unsupported JWT algorithm")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Claims{}, errors.New("invalid JWT signature")
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(j.publicKey, crypto.SHA256, digest[:], signature); err != nil {
		return Claims{}, errors.New("invalid JWT signature")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, errors.New("invalid JWT claims")
	}
	var claims Claims
	if err := json.Unmarshal(payload, &claims); err != nil || claims.UserID == "" || claims.JTI == "" || claims.Expiry <= time.Now().Unix() {
		return Claims{}, errors.New("invalid or expired JWT claims")
	}
	return claims, nil
}
//
