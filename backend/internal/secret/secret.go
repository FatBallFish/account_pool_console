package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
)

const sealedPrefix = "aesgcm:v1:"

type AESGCMSealer struct {
	aead cipher.AEAD
}

func NewAESGCMSealerFromString(key string) (*AESGCMSealer, error) {
	if key == "" {
		return nil, fmt.Errorf("secret master key is required")
	}
	raw := []byte(key)
	switch len(raw) {
	case 16, 24, 32:
	default:
		return nil, fmt.Errorf("secret master key must be 16, 24, or 32 bytes")
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &AESGCMSealer{aead: aead}, nil
}

func (s *AESGCMSealer) Seal(plaintext string) (string, error) {
	if s == nil || s.aead == nil {
		return "", fmt.Errorf("secret sealer is not configured")
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := s.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return sealedPrefix + base64.RawURLEncoding.EncodeToString(sealed), nil
}

func (s *AESGCMSealer) Open(value string) (string, error) {
	if s == nil || s.aead == nil {
		return "", fmt.Errorf("secret sealer is not configured")
	}
	if len(value) <= len(sealedPrefix) || value[:len(sealedPrefix)] != sealedPrefix {
		return "", fmt.Errorf("unsupported sealed value")
	}
	raw, err := base64.RawURLEncoding.DecodeString(value[len(sealedPrefix):])
	if err != nil {
		return "", err
	}
	nonceSize := s.aead.NonceSize()
	if len(raw) < nonceSize {
		return "", fmt.Errorf("sealed value is too short")
	}
	nonce := raw[:nonceSize]
	ciphertext := raw[nonceSize:]
	plaintext, err := s.aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}

func PrefixSuffix(value string) (string, string) {
	if len(value) <= 8 {
		return value, ""
	}
	return value[:4], value[len(value)-4:]
}
