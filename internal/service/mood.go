package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/theYernar/nuri-backend/internal/domain"
	"github.com/theYernar/nuri-backend/internal/push"
	"github.com/theYernar/nuri-backend/internal/realtime"
	"github.com/theYernar/nuri-backend/internal/repository"
	"github.com/theYernar/nuri-backend/internal/repository/sqlcgen"
)

type MoodService struct {
	log   *slog.Logger
	db    repository.DB
	hub   realtime.Publisher
	pushQ push.Dispatcher
}

func NewMoodService(
	log *slog.Logger,
	db repository.DB,
	hub realtime.Publisher,
	pushQ push.Dispatcher,
) *MoodService {
	return &MoodService{
		log:   log,
		db:    db,
		hub:   hub,
		pushQ: pushQ,
	}
}

func (s *MoodService) SetMood(ctx context.Context, userID uuid.UUID, emoji string, rawText *string) (*domain.Mood, error) {
	if !domain.IsValidMoodEmoji(emoji) {
		return nil, domain.NewValidationError("unsupported mood emoji")
	}
	text, err := domain.ValidateMoodText(rawText)
	if err != nil {
		return nil, err
	}

	userRow, err := s.db.GetUserByID(ctx, userID)
	if err != nil {
		if repository.IsNotFound(err) {
			return nil, domain.ErrUnauthorized
		}
		return nil, fmt.Errorf("get user: %w", err)
	}
	if !userRow.PairID.Valid {
		return nil, domain.ErrNotPaired
	}

	mRow, err := s.db.UpsertMood(ctx, sqlcgen.UpsertMoodParams{
		UserID: userID,
		Emoji:  emoji,
		Text:   repository.TextFromPtr(text),
	})
	if err != nil {
		return nil, fmt.Errorf("upsert mood: %w", err)
	}
	mood := repository.ToDomainMood(mRow)

	if pairRow, err := s.db.GetPairByID(ctx, userRow.PairID.UUID); err == nil {
		partnerID := repository.ToDomainPair(pairRow).PartnerID(userID)
		s.hub.SendToUser(partnerID, realtime.NewEvent(realtime.EventMoodUpdated, map[string]any{
			"user_id": userID,
			"mood": map[string]any{
				"emoji":      mood.Emoji,
				"text":       mood.Text,
				"updated_at": mood.UpdatedAt.UTC(),
			},
		}))

		if partnerRow, err := s.db.GetUserByID(ctx, partnerID); err == nil && partnerRow.PushToken.Valid {
			// Privacy-safe push: do not leak mood text through FCM/APNs.
			s.pushQ.Enqueue(push.Message{
				UserID:     partnerRow.ID,
				Platform:   repository.ToDomainPlatform(partnerRow.Platform),
				Token:      partnerRow.PushToken.String,
				Title:      userRow.Name,
				Body:       fmt.Sprintf("%s обновил(а) настроение", userRow.Name),
				WidgetSync: true,
				Data: map[string]string{
					"type": realtime.EventMoodUpdated,
				},
			})
		}
	}

	return &mood, nil
}

func (s *MoodService) DeleteMood(ctx context.Context, userID uuid.UUID) error {
	userRow, err := s.db.GetUserByID(ctx, userID)
	if err != nil {
		if repository.IsNotFound(err) {
			return domain.ErrUnauthorized
		}
		return fmt.Errorf("get user: %w", err)
	}
	if !userRow.PairID.Valid {
		return domain.ErrNotPaired
	}

	if err := s.db.DeleteMood(ctx, userID); err != nil {
		return fmt.Errorf("delete mood: %w", err)
	}

	if pairRow, err := s.db.GetPairByID(ctx, userRow.PairID.UUID); err == nil {
		partnerID := repository.ToDomainPair(pairRow).PartnerID(userID)
		s.hub.SendToUser(partnerID, realtime.NewEvent(realtime.EventMoodUpdated, map[string]any{
			"user_id": userID,
			"mood":    nil,
		}))

		if partnerRow, err := s.db.GetUserByID(ctx, partnerID); err == nil && partnerRow.PushToken.Valid {
			// Silent widget-sync push so the partner's home screen widget clears
			// the mood immediately even when their app is closed.
			s.pushQ.Enqueue(push.Message{
				UserID:     partnerRow.ID,
				Platform:   repository.ToDomainPlatform(partnerRow.Platform),
				Token:      partnerRow.PushToken.String,
				WidgetSync: true,
				Data: map[string]string{
					"type": realtime.EventMoodUpdated,
				},
			})
		}
	}
	return nil
}
