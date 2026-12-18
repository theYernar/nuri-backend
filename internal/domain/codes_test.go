package domain

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestGenerateAndNormalizeInviteCode(t *testing.T) {
	seen := make(map[string]struct{}, 500)
	for i := 0; i < 500; i++ {
		code, err := GenerateInviteCode()
		if err != nil {
			t.Fatalf("GenerateInviteCode failed: %v", err)
		}
		if len(code) != InviteCodeLength {
			t.Fatalf("expected length %d, got %d (%q)", InviteCodeLength, len(code), code)
		}
		if strings.ContainsAny(code, "01OI") {
			t.Fatalf("generated code contains ambiguous character: %q", code)
		}
		seen[code] = struct{}{}

		formatted := FormatInviteCode(code)
		if len(formatted) != 9 || formatted[4] != '-' {
			t.Fatalf("unexpected formatted code: %q", formatted)
		}

		norm, err := NormalizeInviteCode(strings.ToLower(" " + formatted + " "))
		if err != nil {
			t.Fatalf("NormalizeInviteCode(%q) failed: %v", formatted, err)
		}
		if norm != code {
			t.Fatalf("expected %q, got %q", code, norm)
		}
	}
	if len(seen) < 495 {
		t.Fatalf("expected high entropy, got only %d unique codes out of 500", len(seen))
	}
}

func TestNormalizeInviteCodeRejectsInvalid(t *testing.T) {
	invalid := []string{
		"",
		"K7QM4XP",    // 7 chars
		"K7QM4XPAA",  // 9 chars
		"K7QM-0XPA",  // forbidden '0'
		"K7QM-OXPA",  // forbidden 'O'
		"K7QM-1XPA",  // forbidden '1'
		"K7QM-IXPA",  // forbidden 'I'
		"K7QM_4XPA",  // invalid char
		"АБВГ-ДЕЖЗ",  // non-ASCII
	}
	for _, in := range invalid {
		if _, err := NormalizeInviteCode(in); err == nil {
			t.Errorf("expected error for invalid code %q", in)
		}
	}
}

func TestDeviceTokenHash(t *testing.T) {
	raw, hash, err := GenerateDeviceToken()
	if err != nil {
		t.Fatalf("GenerateDeviceToken failed: %v", err)
	}
	if len(raw) < 40 {
		t.Fatalf("token unexpectedly short: %d", len(raw))
	}
	if len(hash) != 32 {
		t.Fatalf("expected 32-byte SHA-256 hash, got %d", len(hash))
	}
	if !bytes.Equal(hash, HashDeviceToken(raw)) {
		t.Fatal("HashDeviceToken mismatch")
	}
}

func TestValidateStartedOn(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

	d, err := ValidateStartedOn("2024-02-14", now, "Asia/Almaty")
	if err != nil {
		t.Fatalf("valid date rejected: %v", err)
	}
	if d.Format("2006-01-02") != "2024-02-14" {
		t.Fatalf("unexpected date: %v", d)
	}

	if _, err := ValidateStartedOn("2026-12-17", now, "UTC"); err == nil {
		t.Fatal("expected future date to fail")
	}
	if _, err := ValidateStartedOn("1949-12-31", now, "UTC"); err == nil {
		t.Fatal("expected date before 1950 to fail")
	}
	if _, err := ValidateStartedOn("14-02-2024", now, "UTC"); err == nil {
		t.Fatal("expected bad format to fail")
	}
}

func TestValidationHelpers(t *testing.T) {
	if _, err := ValidateName("   "); err == nil {
		t.Fatal("blank name should fail")
	}
	if name, err := ValidateName("  Ернар  "); err != nil || name != "Ернар" {
		t.Fatalf("expected trimmed Cyrillic name, got %q, %v", name, err)
	}
	if _, err := ValidateName(strings.Repeat("а", 31)); err == nil {
		t.Fatal("31-rune name should fail")
	}
	if _, err := ValidateNoteText(strings.Repeat("ж", 151)); err == nil {
		t.Fatal("151-rune note should fail")
	}
	if c, err := ValidateBGColor("#ff7a9a"); err != nil || c != "#FF7A9A" {
		t.Fatalf("expected #FF7A9A, got %q, %v", c, err)
	}
	if _, err := ValidateBGColor("red"); err == nil {
		t.Fatal("non-hex color should fail")
	}
	validEmojis := []string{
		"❤️", "🥰", "😍", "😘", "🫶", "💖", "❤️‍🔥", "💘", "💋", "🤗", "🥹", "🌹",
		"😂", "🤣", "😊", "😁", "😆", "🥳", "🤩", "😎", "😜", "🤭", "😏", "😇",
		"😮", "🤯", "😱", "😢", "😭", "🥺", "😳", "🫠", "🤔", "😴", "😤", "🫣",
		"😌", "🙃", "🤒", "🥱", "🤧", "💭",
		"🔥", "👍", "👏", "🙌", "👌", "🤝", "💪", "🙏", "✨", "💯", "🎉", "👑",
		"💐", "🥂", "☕", "🍓", "🧸", "🦋", "🌙", "⭐", "🌈", "💌", "🎀", "💫",
	}
	for _, emoji := range validEmojis {
		if !IsValidReactionEmoji(emoji) {
			t.Fatalf("expected reaction emoji %q to be valid", emoji)
		}
		if !IsValidMoodEmoji(emoji) {
			t.Fatalf("expected mood emoji %q to be valid", emoji)
		}
	}
	invalidEmojis := []string{
		"",
		"   ",
		"abc",
		"❤️🔥",
		"❤️ ",
		"\uFE0F",
		"\u200D❤️",
		"❤️\u200D",
		"🏽",
		strings.Repeat("❤️", 6),
	}
	for _, raw := range invalidEmojis {
		if IsValidReactionEmoji(raw) {
			t.Fatalf("expected reaction input %q to be invalid", raw)
		}
		if IsValidMoodEmoji(raw) {
			t.Fatalf("expected mood input %q to be invalid", raw)
		}
	}
}
