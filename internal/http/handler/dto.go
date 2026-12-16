package handler

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/theYernar/nuri-backend/internal/domain"
	"github.com/theYernar/nuri-backend/internal/media"
)

type NullableString struct {
	Set   bool
	Value *string
}

func (ns *NullableString) UnmarshalJSON(data []byte) error {
	ns.Set = true
	if string(data) == "null" {
		ns.Value = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	ns.Value = &s
	return nil
}

type UserDTO struct {
	ID        uuid.UUID       `json:"id"`
	Name      string          `json:"name"`
	AvatarURL *string         `json:"avatar_url"`
	Platform  domain.Platform `json:"platform"`
	Timezone  string          `json:"timezone"`
	CreatedAt time.Time       `json:"created_at"`
}

type PublicUserDTO struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	AvatarURL *string   `json:"avatar_url"`
}

type MoodDTO struct {
	Emoji     string    `json:"emoji"`
	Text      *string   `json:"text"`
	UpdatedAt time.Time `json:"updated_at"`
}

type MemberDTO struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	AvatarURL *string   `json:"avatar_url"`
	Mood      *MoodDTO  `json:"mood"`
}

type PairDTO struct {
	ID          uuid.UUID `json:"id"`
	StartedOn   *string   `json:"started_on"`
	ConnectedAt time.Time `json:"connected_at"`
}

type PairRequestDTO struct {
	ID        uuid.UUID               `json:"id"`
	Direction domain.RequestDirection `json:"direction"`
	Other     PublicUserDTO           `json:"other"`
	CreatedAt time.Time               `json:"created_at"`
	ExpiresAt time.Time               `json:"expires_at"`
}

type ReactionDTO struct {
	MomentID  uuid.UUID `json:"moment_id,omitempty"`
	Emoji     string    `json:"emoji"`
	CreatedAt time.Time `json:"created_at"`
}

type MomentDTO struct {
	ID        uuid.UUID           `json:"id"`
	Type      domain.MomentType   `json:"type"`
	Source    *domain.PhotoSource `json:"source,omitempty"`
	ImageURL  *string             `json:"image_url,omitempty"`
	ThumbURL  *string             `json:"thumb_url,omitempty"`
	Width     *int                `json:"width,omitempty"`
	Height    *int                `json:"height,omitempty"`
	Text      *string             `json:"text,omitempty"`
	BGColor   *string             `json:"bg_color,omitempty"`
	CreatedAt time.Time           `json:"created_at"`
	Reaction  *ReactionDTO        `json:"reaction"`
}

type PairStateDTO struct {
	Pair          PairDTO    `json:"pair"`
	Me            MemberDTO  `json:"me"`
	Partner       MemberDTO  `json:"partner"`
	MyMoment      *MomentDTO `json:"my_moment"`
	PartnerMoment *MomentDTO `json:"partner_moment"`
}

type WidgetStateDTO struct {
	Paired        bool       `json:"paired"`
	StartedOn     *string    `json:"started_on"`
	Partner       *MemberDTO `json:"partner"`
	PartnerMoment *MomentDTO `json:"partner_moment"`
}

func toUserDTO(u domain.User, signer *media.Signer) UserDTO {
	return UserDTO{
		ID:        u.ID,
		Name:      u.Name,
		AvatarURL: signer.SignOptionalURL(u.AvatarKey),
		Platform:  u.Platform,
		Timezone:  u.Timezone,
		CreatedAt: u.CreatedAt.UTC(),
	}
}

func toPublicUserDTO(u domain.PublicUser, signer *media.Signer) PublicUserDTO {
	return PublicUserDTO{
		ID:        u.ID,
		Name:      u.Name,
		AvatarURL: signer.SignOptionalURL(u.AvatarKey),
	}
}

func toMoodDTO(m *domain.Mood) *MoodDTO {
	if m == nil {
		return nil
	}
	return &MoodDTO{
		Emoji:     m.Emoji,
		Text:      m.Text,
		UpdatedAt: m.UpdatedAt.UTC(),
	}
}

func toMemberDTO(m domain.PairMember, signer *media.Signer) MemberDTO {
	return MemberDTO{
		ID:        m.User.ID,
		Name:      m.User.Name,
		AvatarURL: signer.SignOptionalURL(m.User.AvatarKey),
		Mood:      toMoodDTO(m.Mood),
	}
}

func formatDatePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format("2006-01-02")
	return &s
}

func formatInviteCodePtr(raw *string) *string {
	if raw == nil || *raw == "" {
		return nil
	}
	f := domain.FormatInviteCode(*raw)
	return &f
}

func toPairDTO(p domain.Pair) PairDTO {
	return PairDTO{
		ID:          p.ID,
		StartedOn:   formatDatePtr(p.StartedOn),
		ConnectedAt: p.CreatedAt.UTC(),
	}
}

func toPairRequestDTO(req *domain.PairRequestView, signer *media.Signer) *PairRequestDTO {
	if req == nil {
		return nil
	}
	return &PairRequestDTO{
		ID:        req.ID,
		Direction: req.Direction,
		Other:     toPublicUserDTO(req.Other, signer),
		CreatedAt: req.CreatedAt.UTC(),
		ExpiresAt: req.ExpiresAt.UTC(),
	}
}

func toReactionDTO(r *domain.Reaction, includeMomentID bool) *ReactionDTO {
	if r == nil {
		return nil
	}
	dto := &ReactionDTO{
		Emoji:     r.Emoji,
		CreatedAt: r.CreatedAt.UTC(),
	}
	if includeMomentID {
		dto.MomentID = r.MomentID
	}
	return dto
}

func toMomentDTO(m *domain.Moment, signer *media.Signer) *MomentDTO {
	if m == nil {
		return nil
	}
	return &MomentDTO{
		ID:        m.ID,
		Type:      m.Type,
		Source:    m.Source,
		ImageURL:  signer.SignOptionalURL(m.ImageKey),
		ThumbURL:  signer.SignOptionalURL(m.ThumbKey),
		Width:     m.Width,
		Height:    m.Height,
		Text:      m.Text,
		BGColor:   m.BGColor,
		CreatedAt: m.CreatedAt.UTC(),
		Reaction:  toReactionDTO(m.Reaction, false),
	}
}

func toPairStateDTO(ps *domain.PairState, signer *media.Signer) PairStateDTO {
	return PairStateDTO{
		Pair:          toPairDTO(ps.Pair),
		Me:            toMemberDTO(ps.Me, signer),
		Partner:       toMemberDTO(ps.Partner, signer),
		MyMoment:      toMomentDTO(ps.MyMoment, signer),
		PartnerMoment: toMomentDTO(ps.PartnerMoment, signer),
	}
}

func toWidgetStateDTO(ws *domain.WidgetState, signer *media.Signer) WidgetStateDTO {
	var partner *MemberDTO
	if ws.Partner != nil {
		m := toMemberDTO(*ws.Partner, signer)
		partner = &m
	}
	return WidgetStateDTO{
		Paired:        ws.Paired,
		StartedOn:     formatDatePtr(ws.StartedOn),
		Partner:       partner,
		PartnerMoment: toMomentDTO(ws.PartnerMoment, signer),
	}
}
