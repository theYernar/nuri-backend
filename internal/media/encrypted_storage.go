package media

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

var (
	encryptedMagic = []byte("NURI1")
	// ErrMediaDecryptFailed indicates an encrypted media blob failed AES-GCM authentication.
	ErrMediaDecryptFailed = errors.New("media decryption failed")
)

// ParseEncryptionKey parses a 32-byte AES-256 key encoded as hex (64 chars)
// or base64 (standard/URL, with or without padding).
func ParseEncryptionKey(raw string) ([]byte, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return nil, fmt.Errorf("media encryption key is empty")
	}

	if len(cleaned) == 64 {
		if b, err := hex.DecodeString(cleaned); err == nil && len(b) == 32 {
			return b, nil
		}
	}

	decoders := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, enc := range decoders {
		if b, err := enc.DecodeString(cleaned); err == nil && len(b) == 32 {
			return b, nil
		}
	}

	return nil, fmt.Errorf("MEDIA_ENCRYPTION_KEY must decode to exactly 32 bytes (64 hex chars or base64)")
}

// EncryptedStorage transparently encrypts and decrypts media blobs using AES-256-GCM
// with a fresh 12-byte random nonce and the media key bound as Additional Authenticated Data (AAD).
type EncryptedStorage struct {
	inner Storage
	aead  cipher.AEAD
}

func NewEncryptedStorage(inner Storage, key32 []byte) (*EncryptedStorage, error) {
	if len(key32) != 32 {
		return nil, fmt.Errorf("encryption key must be 32 bytes, got %d", len(key32))
	}
	block, err := aes.NewCipher(key32)
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create aes-gcm: %w", err)
	}
	return &EncryptedStorage{
		inner: inner,
		aead:  aead,
	}, nil
}

func (s *EncryptedStorage) Put(ctx context.Context, key string, data []byte) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return fmt.Errorf("generate nonce: %w", err)
	}

	out := make([]byte, 0, len(encryptedMagic)+len(nonce)+len(data)+s.aead.Overhead())
	out = append(out, encryptedMagic...)
	out = append(out, nonce...)
	out = s.aead.Seal(out, nonce, data, []byte(key))

	return s.inner.Put(ctx, key, out)
}

func (s *EncryptedStorage) Open(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	if err := ValidateKey(key); err != nil {
		return nil, 0, err
	}
	rc, _, err := s.inner.Open(ctx, key)
	if err != nil {
		return nil, 0, err
	}
	raw, readErr := io.ReadAll(rc)
	_ = rc.Close()
	if readErr != nil {
		return nil, 0, readErr
	}

	if bytes.HasPrefix(raw, encryptedMagic) {
		nonceStart := len(encryptedMagic)
		nonceEnd := nonceStart + s.aead.NonceSize()
		if len(raw) < nonceEnd+s.aead.Overhead() {
			return nil, 0, ErrMediaDecryptFailed
		}
		nonce := raw[nonceStart:nonceEnd]
		ciphertext := raw[nonceEnd:]
		plaintext, err := s.aead.Open(nil, nonce, ciphertext, []byte(key))
		if err != nil {
			return nil, 0, fmt.Errorf("%w: %v", ErrMediaDecryptFailed, err)
		}
		return io.NopCloser(bytes.NewReader(plaintext)), int64(len(plaintext)), nil
	}

	// Seamless fallback for legacy unencrypted JPEGs written before encryption was enabled.
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xD8 {
		return io.NopCloser(bytes.NewReader(raw)), int64(len(raw)), nil
	}

	return nil, 0, ErrMediaDecryptFailed
}

func (s *EncryptedStorage) Delete(ctx context.Context, keys ...string) error {
	return s.inner.Delete(ctx, keys...)
}

func (s *EncryptedStorage) ListAll(ctx context.Context) ([]StoredFile, error) {
	return s.inner.ListAll(ctx)
}
