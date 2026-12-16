package repository

import (
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/theYernar/nuri-backend/internal/domain"
	"github.com/theYernar/nuri-backend/internal/repository/sqlcgen"
)

func TextFromPtr(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func TextFromString(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: true}
}

func PtrFromText(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	s := t.String
	return &s
}

func Int4FromPtr(v *int) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*v), Valid: true}
}

func PtrFromInt4(v pgtype.Int4) *int {
	if !v.Valid {
		return nil
	}
	i := int(v.Int32)
	return &i
}

func DateFromPtr(t *time.Time) pgtype.Date {
	if t == nil {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: *t, Valid: true}
}

func PtrFromDate(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	t := time.Date(d.Time.Year(), d.Time.Month(), d.Time.Day(), 0, 0, 0, 0, time.UTC)
	return &t
}

func PtrFromNullUUID(u uuid.NullUUID) *uuid.UUID {
	if !u.Valid {
		return nil
	}
	id := u.UUID
	return &id
}

func NullUUIDFromPtr(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

func ToDomainPlatform(p sqlcgen.Platform) domain.Platform {
	return domain.Platform(p)
}

func ToSQLPlatform(p domain.Platform) sqlcgen.Platform {
	return sqlcgen.Platform(p)
}

func ToDomainUser(u sqlcgen.User) domain.User {
	return domain.User{
		ID:         u.ID,
		Name:       u.Name,
		AvatarKey:  PtrFromText(u.AvatarKey),
		InviteCode: PtrFromText(u.InviteCode),
		PairID:     PtrFromNullUUID(u.PairID),
		Platform:   ToDomainPlatform(u.Platform),
		PushToken:  PtrFromText(u.PushToken),
		Timezone:   u.Timezone,
		CreatedAt:  u.CreatedAt,
		LastSeenAt: u.LastSeenAt,
	}
}

func ToDomainPair(p sqlcgen.Pair) domain.Pair {
	return domain.Pair{
		ID:        p.ID,
		UserAID:   p.UserAID,
		UserBID:   p.UserBID,
		StartedOn: PtrFromDate(p.StartedOn),
		CreatedAt: p.CreatedAt,
	}
}

func ToDomainPairRequest(r sqlcgen.PairRequest) domain.PairRequest {
	return domain.PairRequest{
		ID:          r.ID,
		RequesterID: r.RequesterID,
		OwnerID:     r.OwnerID,
		Code:        r.Code,
		CreatedAt:   r.CreatedAt,
		ExpiresAt:   r.ExpiresAt,
	}
}

func ToDomainReaction(r sqlcgen.Reaction) domain.Reaction {
	return domain.Reaction{
		MomentID:  r.MomentID,
		ReactorID: r.ReactorID,
		Emoji:     r.Emoji,
		CreatedAt: r.CreatedAt,
	}
}

func ToDomainMoment(m sqlcgen.Moment, reaction *domain.Reaction) domain.Moment {
	var src *domain.PhotoSource
	if m.Source.Valid {
		s := domain.PhotoSource(m.Source.String)
		src = &s
	}
	return domain.Moment{
		ID:        m.ID,
		PairID:    m.PairID,
		SenderID:  m.SenderID,
		Type:      domain.MomentType(m.Type),
		Source:    src,
		ImageKey:  PtrFromText(m.ImageKey),
		ThumbKey:  PtrFromText(m.ThumbKey),
		Width:     PtrFromInt4(m.Width),
		Height:    PtrFromInt4(m.Height),
		Text:      PtrFromText(m.Text),
		BGColor:   PtrFromText(m.BgColor),
		CreatedAt: m.CreatedAt,
		Reaction:  reaction,
	}
}

func ToDomainMood(m sqlcgen.Mood) domain.Mood {
	return domain.Mood{
		UserID:    m.UserID,
		Emoji:     m.Emoji,
		Text:      PtrFromText(m.Text),
		UpdatedAt: m.UpdatedAt,
	}
}
