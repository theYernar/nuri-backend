package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
)

const (
	// 32 unambiguously readable characters (excludes 0/O, 1/I).
	inviteAlphabet   = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	InviteCodeLength = 8
	DeviceTokenBytes = 32
)

var inviteAlphabetSet = func() [256]bool {
	var set [256]bool
	for i := 0; i < len(inviteAlphabet); i++ {
		set[inviteAlphabet[i]] = true
	}
	return set
}()

// GenerateInviteCode creates a cryptographically random 8-character raw invite code (e.g. "K7QM4XPA").
func GenerateInviteCode() (string, error) {
	buf := make([]byte, InviteCodeLength)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("rand read invite code: %w", err)
	}
	out := make([]byte, InviteCodeLength)
	for i, b := range buf {
		// Alphabet length is 32 (power of 2), so b&0x1F has zero modulo bias.
		out[i] = inviteAlphabet[b&0x1F]
	}
	return string(out), nil
}

// FormatInviteCode formats a raw 8-char code as "XXXX-XXXX" for display.
func FormatInviteCode(raw string) string {
	if len(raw) != InviteCodeLength {
		return raw
	}
	return raw[:4] + "-" + raw[4:]
}

// NormalizeInviteCode strips whitespace/hyphens, uppercases, and validates the code.
func NormalizeInviteCode(input string) (string, error) {
	var b strings.Builder
	b.Grow(InviteCodeLength)
	for _, r := range input {
		if r == '-' || r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			continue
		}
		if r >= 'a' && r <= 'z' {
			r -= 'a' - 'A'
		}
		if r > 127 || !inviteAlphabetSet[byte(r)] {
			return "", NewValidationError("invalid invite code format")
		}
		b.WriteByte(byte(r))
	}
	code := b.String()
	if len(code) != InviteCodeLength {
		return "", NewValidationError("invite code must be 8 characters")
	}
	return code, nil
}

// GenerateDeviceToken generates a 32-byte base64url token and its SHA-256 hash.
func GenerateDeviceToken() (raw string, hash []byte, err error) {
	buf := make([]byte, DeviceTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", nil, fmt.Errorf("rand read device token: %w", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	return raw, HashDeviceToken(raw), nil
}

// HashDeviceToken returns the SHA-256 digest of a raw device token.
func HashDeviceToken(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}
