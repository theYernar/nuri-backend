package domain

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

type Platform string

const (
	PlatformIOS     Platform = "ios"
	PlatformAndroid Platform = "android"
)

func (p Platform) IsValid() bool {
	return p == PlatformIOS || p == PlatformAndroid
}

type MomentType string

const (
	MomentPhoto   MomentType = "photo"
	MomentDrawing MomentType = "drawing"
	MomentNote    MomentType = "note"
)

func (t MomentType) IsValid() bool {
	return t == MomentPhoto || t == MomentDrawing || t == MomentNote
}

type PhotoSource string

const (
	PhotoSourceGallery PhotoSource = "gallery"
	PhotoSourceCamera  PhotoSource = "camera"
)

func (s PhotoSource) IsValid() bool {
	return s == PhotoSourceGallery || s == PhotoSourceCamera
}

type RequestDirection string

const (
	DirectionIncoming RequestDirection = "incoming"
	DirectionOutgoing RequestDirection = "outgoing"
)

const maxReactionEmojiBytes = 32

func isEmojiBaseRune(r rune) bool {
	return (r >= 0x2600 && r <= 0x27BF) ||
		(r >= 0x2B00 && r <= 0x2BFF) ||
		(r >= 0x1F300 && r <= 0x1FAFF && (r < 0x1F3FB || r > 0x1F3FF))
}

func isEmojiSkinToneRune(r rune) bool {
	return r >= 0x1F3FB && r <= 0x1F3FF
}

// isValidSingleEmoji validates a single emoji grapheme (including optional
// VS16, skin tone modifier, or ZWJ sequence such as ❤️‍🔥) while rejecting plain
// text, whitespace, control characters, empty strings, and multi-emoji payloads.
func isValidSingleEmoji(emoji string) bool {
	if emoji == "" || len(emoji) > maxReactionEmojiBytes || !utf8.ValidString(emoji) {
		return false
	}

	const maxZWJComponents = 4
	components := 0
	expectBase := true
	seenVS16 := false
	seenSkinTone := false

	for _, r := range emoji {
		switch {
		case isEmojiBaseRune(r):
			if !expectBase {
				return false
			}
			components++
			if components > maxZWJComponents {
				return false
			}
			expectBase = false
			seenVS16 = false
			seenSkinTone = false
		case r == 0xFE0F:
			if expectBase || seenVS16 {
				return false
			}
			seenVS16 = true
		case isEmojiSkinToneRune(r):
			if expectBase || seenSkinTone {
				return false
			}
			seenSkinTone = true
		case r == 0x200D:
			if expectBase {
				return false
			}
			expectBase = true
		default:
			return false
		}
	}

	return components > 0 && !expectBase
}

func IsValidReactionEmoji(emoji string) bool {
	return isValidSingleEmoji(emoji)
}

func IsValidMoodEmoji(emoji string) bool {
	return isValidSingleEmoji(emoji)
}

const (
	MaxNameRunes     = 30
	MaxNoteRunes     = 150
	MaxMoodTextRunes = 40
	DefaultNoteColor = "#FF7A9A"
	MinStartedYear   = 1950
)

var hexColorRe = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

func ValidateName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(name)
	if n < 1 || n > MaxNameRunes {
		return "", NewValidationError("name must be between 1 and 30 characters")
	}
	return name, nil
}

func ValidateTimezone(raw string) (string, error) {
	tz := strings.TrimSpace(raw)
	if tz == "" {
		return "UTC", nil
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return "", NewValidationError("invalid IANA timezone")
	}
	return tz, nil
}

func ValidateNoteText(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(text)
	if n < 1 || n > MaxNoteRunes {
		return "", NewValidationError("note text must be between 1 and 150 characters")
	}
	return text, nil
}

func ValidateBGColor(raw string) (string, error) {
	c := strings.TrimSpace(raw)
	if c == "" {
		return DefaultNoteColor, nil
	}
	if !hexColorRe.MatchString(c) {
		return "", NewValidationError("bg_color must be a hex color like #FF7A9A")
	}
	return strings.ToUpper(c), nil
}

func ValidateMoodText(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	t := strings.TrimSpace(*raw)
	if t == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(t) > MaxMoodTextRunes {
		return nil, NewValidationError("mood text must be at most 40 characters")
	}
	return &t, nil
}

func ValidateStartedOn(dateStr string, now time.Time, userTZ string) (time.Time, error) {
	d, err := time.Parse("2006-01-02", strings.TrimSpace(dateStr))
	if err != nil {
		return time.Time{}, NewValidationError("started_on must be in YYYY-MM-DD format")
	}
	if d.Year() < MinStartedYear {
		return time.Time{}, NewValidationError("started_on cannot be earlier than 1950-01-01")
	}
	loc, err := time.LoadLocation(userTZ)
	if err != nil {
		loc = time.UTC
	}
	localNow := now.In(loc)
	today := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, time.UTC)
	if d.After(today) {
		return time.Time{}, NewValidationError("started_on cannot be in the future")
	}
	return d, nil
}

func OrderedUUIDs(a, b uuid.UUID) (uuid.UUID, uuid.UUID) {
	if strings.Compare(a.String(), b.String()) <= 0 {
		return a, b
	}
	return b, a
}

type User struct {
	ID         uuid.UUID
	Name       string
	AvatarKey  *string
	InviteCode *string
	PairID     *uuid.UUID
	Platform   Platform
	PushToken  *string
	Timezone   string
	CreatedAt  time.Time
	LastSeenAt time.Time
}

type Pair struct {
	ID        uuid.UUID
	UserAID   uuid.UUID
	UserBID   uuid.UUID
	StartedOn *time.Time
	CreatedAt time.Time
}

func (p Pair) PartnerID(me uuid.UUID) uuid.UUID {
	if p.UserAID == me {
		return p.UserBID
	}
	return p.UserAID
}

type PairRequest struct {
	ID          uuid.UUID
	RequesterID uuid.UUID
	OwnerID     uuid.UUID
	Code        string
	CreatedAt   time.Time
	ExpiresAt   time.Time
}

type PairRequestView struct {
	ID        uuid.UUID
	Direction RequestDirection
	Other     PublicUser
	CreatedAt time.Time
	ExpiresAt time.Time
}

type PublicUser struct {
	ID        uuid.UUID
	Name      string
	AvatarKey *string
}

type Moment struct {
	ID        uuid.UUID
	PairID    uuid.UUID
	SenderID  uuid.UUID
	Type      MomentType
	Source    *PhotoSource
	ImageKey  *string
	ThumbKey  *string
	Width     *int
	Height    *int
	Text      *string
	BGColor   *string
	CreatedAt time.Time
	Reaction  *Reaction
}

type Reaction struct {
	MomentID  uuid.UUID
	ReactorID uuid.UUID
	Emoji     string
	CreatedAt time.Time
}

type Mood struct {
	UserID    uuid.UUID
	Emoji     string
	Text      *string
	UpdatedAt time.Time
}

type PairMember struct {
	User User
	Mood *Mood
}

type PairState struct {
	Pair          Pair
	Me            PairMember
	Partner       PairMember
	MyMoment      *Moment
	PartnerMoment *Moment
}

type WidgetState struct {
	Paired        bool
	StartedOn     *time.Time
	Partner       *PairMember
	PartnerMoment *Moment
}
