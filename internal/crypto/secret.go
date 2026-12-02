package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// LoadOrCreateKey loads a 32-byte AES-256 key from disk or generates one if missing.
func LoadOrCreateKey(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		if len(data) == 32 {
			return data, nil
		}
		if decoded, decErr := base64.StdEncoding.DecodeString(string(data)); decErr == nil && len(decoded) == 32 {
			return decoded, nil
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	if mkErr := os.MkdirAll(filepath.Dir(path), 0o777); mkErr != nil {
		return nil, mkErr
	}
	key := make([]byte, 32)
	if _, randErr := io.ReadFull(rand.Reader, key); randErr != nil {
		return nil, randErr
	}
	encoded := base64.StdEncoding.EncodeToString(key)
	if writeErr := os.WriteFile(path, []byte(encoded), 0o600); writeErr != nil {
		return nil, writeErr
	}
	return key, nil
}

// Encrypt encrypts plaintext using AES-GCM and returns a base64 string.
func Encrypt(key []byte, plaintext string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// Decrypt decrypts a base64 AES-GCM ciphertext back to plaintext.
func Decrypt(key []byte, encoded string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize {
		return "", errors.New("ciphertext too short")
	}
	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}
