package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/theYernar/nuri-backend/internal/domain"
	"github.com/theYernar/nuri-backend/internal/media"
	"github.com/theYernar/nuri-backend/internal/push"
	"github.com/theYernar/nuri-backend/internal/realtime"
	"github.com/theYernar/nuri-backend/internal/repository"
	"github.com/theYernar/nuri-backend/internal/repository/sqlcgen"
)

type CreateMomentInput struct {
	Type      domain.MomentType
	Source    string
	FileBytes []byte
	Text      string
	BGColor   string
}

type MomentService struct {
	log     *slog.Logger
	db      repository.DB
	storage media.Storage
	signer  *media.Signer
	hub     realtime.Publisher
	pushQ   push.Dispatcher
}

func NewMomentService(
	log *slog.Logger,
	db repository.DB,
	storage media.Storage,
	signer *media.Signer,
	hub realtime.Publisher,
	pushQ push.Dispatcher,
) *MomentService {
	return &MomentService{
		log:     log,
		db:      db,
		storage: storage,
		signer:  signer,
		hub:     hub,
		pushQ:   pushQ,
	}
}

func (s *MomentService) CreateMoment(ctx context.Context, senderID uuid.UUID, in CreateMomentInput) (*domain.Moment, error) {
	if !in.Type.IsValid() {
		return nil, domain.NewValidationError("type must be 'photo', 'drawing', or 'note'")
	}

	var (
		processed *media.ProcessedMomentImage
		sourcePtr *string
		textPtr   *string
		colorPtr  *string
		err       error
	)

	switch in.Type {
	case domain.MomentPhoto:
		if len(in.FileBytes) == 0 {
			return nil, domain.NewValidationError("file is required for photo moment")
		}
		src := domain.PhotoSourceGallery
		if in.Source != "" {
			src = domain.PhotoSource(in.Source)
			if !src.IsValid() {
				return nil, domain.NewValidationError("source must be 'gallery' or 'camera'")
			}
		}
		sVal := string(src)
		sourcePtr = &sVal

		processed, err = media.ProcessMomentImage(in.FileBytes)
		if err != nil {
			return nil, err
		}

	case domain.MomentDrawing:
		if len(in.FileBytes) == 0 {
			return nil, domain.NewValidationError("file is required for drawing moment")
		}
		processed, err = media.ProcessMomentImage(in.FileBytes)
		if err != nil {
			return nil, err
		}

	case domain.MomentNote:
		cleanText, err := domain.ValidateNoteText(in.Text)
		if err != nil {
			return nil, err
		}
		cleanColor, err := domain.ValidateBGColor(in.BGColor)
		if err != nil {
			return nil, err
		}
		textPtr = &cleanText
		colorPtr = &cleanColor
	}

	// Fast-path check before writing files to disk.
	preUser, err := s.db.GetUserByID(ctx, senderID)
	if err != nil {
		if repository.IsNotFound(err) {
			return nil, domain.ErrUnauthorized
		}
		return nil, fmt.Errorf("get sender: %w", err)
	}
	if !preUser.PairID.Valid {
		return nil, domain.ErrNotPaired
	}

	momentID := uuid.New()
	var imageKeyPtr, thumbKeyPtr *string
	var widthPtr, heightPtr *int
	var uploadedKeys []string

	if processed != nil {
		imgKey := fmt.Sprintf("moments/%s/%s_full.jpg", preUser.PairID.UUID.String(), momentID.String())
		thumbKey := fmt.Sprintf("moments/%s/%s_thumb.jpg", preUser.PairID.UUID.String(), momentID.String())
		if err := s.storage.Put(ctx, imgKey, processed.FullJPEG); err != nil {
			return nil, fmt.Errorf("store full moment image: %w", err)
		}
		uploadedKeys = append(uploadedKeys, imgKey)

		if err := s.storage.Put(ctx, thumbKey, processed.ThumbJPEG); err != nil {
			_ = s.storage.Delete(ctx, uploadedKeys...)
			return nil, fmt.Errorf("store thumb moment image: %w", err)
		}
		uploadedKeys = append(uploadedKeys, thumbKey)

		imageKeyPtr = &imgKey
		thumbKeyPtr = &thumbKey
		w, h := processed.Width, processed.Height
		widthPtr, heightPtr = &w, &h
	}

	var created domain.Moment
	var oldKeys []string
	var senderName string
	var partnerID uuid.UUID

	err = s.db.InTx(ctx, func(q sqlcgen.Querier) error {
		u, err := q.LockUserByID(ctx, senderID)
		if err != nil {
			if repository.IsNotFound(err) {
				return domain.ErrUnauthorized
			}
			return err
		}
		if !u.PairID.Valid {
			return domain.ErrNotPaired
		}
		senderName = u.Name

		pairRow, err := q.GetPairByID(ctx, u.PairID.UUID)
		if err != nil {
			if repository.IsNotFound(err) {
				return domain.ErrNotPaired
			}
			return err
		}
		partnerID = repository.ToDomainPair(pairRow).PartnerID(senderID)

		// Delete previous moment of this sender (cascades old reaction).
		deletedRows, err := q.DeleteMomentByPairAndSender(ctx, sqlcgen.DeleteMomentByPairAndSenderParams{
			PairID:   u.PairID.UUID,
			SenderID: senderID,
		})
		if err != nil {
			return err
		}
		for _, r := range deletedRows {
			if r.ImageKey.Valid {
				oldKeys = append(oldKeys, r.ImageKey.String)
			}
			if r.ThumbKey.Valid {
				oldKeys = append(oldKeys, r.ThumbKey.String)
			}
		}

		mRow, err := q.CreateMoment(ctx, sqlcgen.CreateMomentParams{
			ID:       momentID,
			PairID:   u.PairID.UUID,
			SenderID: senderID,
			Type:     sqlcgen.MomentType(in.Type),
			Source:   repository.TextFromPtr(sourcePtr),
			ImageKey: repository.TextFromPtr(imageKeyPtr),
			ThumbKey: repository.TextFromPtr(thumbKeyPtr),
			Width:    repository.Int4FromPtr(widthPtr),
			Height:   repository.Int4FromPtr(heightPtr),
			Text:     repository.TextFromPtr(textPtr),
			BgColor:  repository.TextFromPtr(colorPtr),
		})
		if err != nil {
			return err
		}
		created = repository.ToDomainMoment(mRow, nil)
		return nil
	})
	if err != nil {
		if len(uploadedKeys) > 0 {
			_ = s.storage.Delete(ctx, uploadedKeys...)
		}
		return nil, err
	}

	if len(oldKeys) > 0 {
		if delErr := s.storage.Delete(ctx, oldKeys...); delErr != nil {
			s.log.Warn("failed to delete replaced moment files", "keys", oldKeys, "err", delErr)
		}
	}

	imageURL := s.signer.SignOptionalURL(created.ImageKey)
	thumbURL := s.signer.SignOptionalURL(created.ThumbKey)

	s.hub.SendToUser(partnerID, realtime.NewEvent(realtime.EventMomentCreated, map[string]any{
		"moment": map[string]any{
			"id":         created.ID,
			"type":       created.Type,
			"source":     created.Source,
			"image_url":  imageURL,
			"thumb_url":  thumbURL,
			"width":      created.Width,
			"height":     created.Height,
			"text":       created.Text,
			"bg_color":   created.BGColor,
			"created_at": created.CreatedAt.UTC(),
			"reaction":   nil,
		},
	}))

	if partnerRow, err := s.db.GetUserByID(ctx, partnerID); err == nil && partnerRow.PushToken.Valid {
		// Privacy-safe push: never leak note text or signed media URLs through FCM/APNs.
		// Mobile background handler / iOS NSE fetches fresh data from GET /v1/widget over Bearer HTTPS.
		pushData := map[string]string{
			"type":        realtime.EventMomentCreated,
			"moment_id":   created.ID.String(),
			"moment_type": string(created.Type),
		}

		var body string
		switch created.Type {
		case domain.MomentPhoto:
			body = fmt.Sprintf("%s отправил(а) фото 📷", senderName)
		case domain.MomentDrawing:
			body = fmt.Sprintf("%s отправил(а) рисунок 🎨", senderName)
		case domain.MomentNote:
			body = fmt.Sprintf("%s отправил(а) записку 💌", senderName)
		}

		s.pushQ.Enqueue(push.Message{
			UserID:     partnerRow.ID,
			Platform:   repository.ToDomainPlatform(partnerRow.Platform),
			Token:      partnerRow.PushToken.String,
			Title:      senderName,
			Body:       body,
			WidgetSync: true,
			Data:       pushData,
		})
	}

	return &created, nil
}

func (s *MomentService) SetReaction(ctx context.Context, reactorID, momentID uuid.UUID, emoji string) (*domain.Reaction, error) {
	if !domain.IsValidReactionEmoji(emoji) {
		return nil, domain.NewValidationError("unsupported reaction emoji")
	}

	reactorRow, err := s.db.GetUserByID(ctx, reactorID)
	if err != nil {
		if repository.IsNotFound(err) {
			return nil, domain.ErrUnauthorized
		}
		return nil, fmt.Errorf("get reactor: %w", err)
	}
	if !reactorRow.PairID.Valid {
		return nil, domain.ErrNotPaired
	}

	var saved domain.Reaction
	var momentSenderID uuid.UUID
	var shouldNotify bool

	err = s.db.InTx(ctx, func(q sqlcgen.Querier) error {
		m, err := q.GetMomentByID(ctx, momentID)
		if err != nil {
			if repository.IsNotFound(err) {
				return domain.ErrMomentNotFound
			}
			return err
		}
		// Can only react to partner's current moment in our own pair.
		if m.PairID != reactorRow.PairID.UUID || m.SenderID == reactorID {
			return domain.ErrMomentNotFound
		}
		momentSenderID = m.SenderID

		rRow, err := q.UpsertReaction(ctx, sqlcgen.UpsertReactionParams{
			MomentID:  momentID,
			ReactorID: reactorID,
			Emoji:     emoji,
		})
		if err != nil {
			return err
		}
		saved = repository.ToDomainReaction(rRow)

		inserted, err := q.MarkReactionNotified(ctx, sqlcgen.MarkReactionNotifiedParams{
			MomentID:  momentID,
			ReactorID: reactorID,
			Emoji:     emoji,
		})
		if err != nil {
			return err
		}
		shouldNotify = inserted > 0
		return nil
	})
	if err != nil {
		return nil, err
	}

	s.hub.SendToUser(momentSenderID, realtime.NewEvent(realtime.EventReactionUpdated, map[string]any{
		"moment_id":  saved.MomentID,
		"emoji":      saved.Emoji,
		"created_at": saved.CreatedAt.UTC(),
	}))

	if shouldNotify {
		if ownerRow, err := s.db.GetUserByID(ctx, momentSenderID); err == nil && ownerRow.PushToken.Valid {
			s.pushQ.Enqueue(push.Message{
				UserID:   ownerRow.ID,
				Platform: repository.ToDomainPlatform(ownerRow.Platform),
				Token:    ownerRow.PushToken.String,
				Title:    reactorRow.Name,
				Body:     fmt.Sprintf("%s отреагировал(а) %s на твой момент", reactorRow.Name, saved.Emoji),
				Tag:      "reaction:" + saved.MomentID.String(),
				Data: map[string]string{
					"type":      realtime.EventReactionUpdated,
					"moment_id": saved.MomentID.String(),
					"emoji":     saved.Emoji,
				},
			})
		}
	}

	return &saved, nil
}

func (s *MomentService) DeleteReaction(ctx context.Context, reactorID, momentID uuid.UUID) error {
	reactorRow, err := s.db.GetUserByID(ctx, reactorID)
	if err != nil {
		if repository.IsNotFound(err) {
			return domain.ErrUnauthorized
		}
		return fmt.Errorf("get reactor: %w", err)
	}
	if !reactorRow.PairID.Valid {
		return domain.ErrNotPaired
	}

	m, err := s.db.GetMomentByID(ctx, momentID)
	if err != nil {
		if repository.IsNotFound(err) {
			return domain.ErrMomentNotFound
		}
		return fmt.Errorf("get moment: %w", err)
	}
	if m.PairID != reactorRow.PairID.UUID || m.SenderID == reactorID {
		return domain.ErrMomentNotFound
	}

	if _, err := s.db.DeleteReaction(ctx, sqlcgen.DeleteReactionParams{
		MomentID:  momentID,
		ReactorID: reactorID,
	}); err != nil {
		return fmt.Errorf("delete reaction: %w", err)
	}

	s.hub.SendToUser(m.SenderID, realtime.NewEvent(realtime.EventReactionUpdated, map[string]any{
		"moment_id": momentID,
		"emoji":     nil,
	}))
	return nil
}
