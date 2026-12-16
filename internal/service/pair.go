package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/theYernar/nuri-backend/internal/domain"
	"github.com/theYernar/nuri-backend/internal/media"
	"github.com/theYernar/nuri-backend/internal/push"
	"github.com/theYernar/nuri-backend/internal/realtime"
	"github.com/theYernar/nuri-backend/internal/repository"
	"github.com/theYernar/nuri-backend/internal/repository/sqlcgen"
)

type PairService struct {
	log            *slog.Logger
	db             repository.DB
	storage        media.Storage
	signer         *media.Signer
	hub            realtime.Publisher
	pushQ          push.Dispatcher
	pairRequestTTL time.Duration
	now            func() time.Time
}

func NewPairService(
	log *slog.Logger,
	db repository.DB,
	storage media.Storage,
	signer *media.Signer,
	hub realtime.Publisher,
	pushQ push.Dispatcher,
	pairRequestTTL time.Duration,
) *PairService {
	if pairRequestTTL <= 0 {
		pairRequestTTL = 24 * time.Hour
	}
	return &PairService{
		log:            log,
		db:             db,
		storage:        storage,
		signer:         signer,
		hub:            hub,
		pushQ:          pushQ,
		pairRequestTTL: pairRequestTTL,
		now:            time.Now,
	}
}

func (s *PairService) RegenerateInviteCode(ctx context.Context, userID uuid.UUID) (string, error) {
	var newCode string
	var cancelledReqs []sqlcgen.PairRequest

	for attempt := 0; attempt < maxInviteCodeRetries; attempt++ {
		code, err := domain.GenerateInviteCode()
		if err != nil {
			return "", err
		}
		cancelledReqs = nil
		err = s.db.InTx(ctx, func(q sqlcgen.Querier) error {
			u, err := q.LockUserByID(ctx, userID)
			if err != nil {
				if repository.IsNotFound(err) {
					return domain.ErrUnauthorized
				}
				return err
			}
			if u.PairID.Valid {
				return domain.ErrAlreadyPaired
			}
			// Per spec 5.1: regenerating code automatically cancels any incoming request.
			cancelledReqs, err = q.DeleteIncomingPairRequestByOwner(ctx, userID)
			if err != nil {
				return err
			}
			_, err = q.UpdateUserInviteCode(ctx, sqlcgen.UpdateUserInviteCodeParams{
				ID:         userID,
				InviteCode: repository.TextFromString(code),
			})
			return err
		})
		if err == nil {
			newCode = code
			break
		}
		if repository.IsUniqueViolation(err) {
			continue
		}
		return "", err
	}
	if newCode == "" {
		return "", fmt.Errorf("regenerate invite code exceeded retries")
	}

	now := s.now()
	for _, req := range cancelledReqs {
		if !req.ExpiresAt.After(now) {
			continue
		}
		s.hub.SendToUser(req.RequesterID, realtime.NewEvent(realtime.EventPairRequestCancelled, map[string]any{
			"request_id": req.ID,
		}))
		if requesterRow, err := s.db.GetUserByID(ctx, req.RequesterID); err == nil && requesterRow.PushToken.Valid {
			s.pushQ.Enqueue(push.Message{
				UserID:   requesterRow.ID,
				Platform: repository.ToDomainPlatform(requesterRow.Platform),
				Token:    requesterRow.PushToken.String,
				Title:    "Запрос отменён",
				Body:     "Код приглашения был обновлён",
				Data: map[string]string{
					"type":       realtime.EventPairRequestCancelled,
					"request_id": req.ID.String(),
				},
			})
		}
	}

	return newCode, nil
}

func (s *PairService) CreatePairRequest(ctx context.Context, requesterID uuid.UUID, rawCode string) (*domain.PairRequestView, error) {
	code, err := domain.NormalizeInviteCode(rawCode)
	if err != nil {
		return nil, err
	}

	// Step 1: non-locking lookup by invite code.
	ownerPre, err := s.db.GetUserByInviteCode(ctx, repository.TextFromString(code))
	if err != nil {
		if repository.IsNotFound(err) {
			return nil, domain.ErrInviteCodeNotFound
		}
		return nil, fmt.Errorf("lookup invite code: %w", err)
	}
	if ownerPre.ID == requesterID {
		return nil, domain.ErrInviteCodeOwn
	}

	id1, id2 := domain.OrderedUUIDs(requesterID, ownerPre.ID)
	var createdReq sqlcgen.PairRequest
	var requesterUser, ownerUser domain.User
	var lazilyExpired []sqlcgen.PairRequest

	// Step 2: transaction locking both users in deterministic UUID order to prevent deadlocks.
	err = s.db.InTx(ctx, func(q sqlcgen.Querier) error {
		locked, err := q.LockUsersByIDs(ctx, []uuid.UUID{id1, id2})
		if err != nil {
			return err
		}
		var meRow, ownerRow *sqlcgen.User
		for i := range locked {
			switch locked[i].ID {
			case requesterID:
				meRow = &locked[i]
			case ownerPre.ID:
				ownerRow = &locked[i]
			}
		}
		if meRow == nil {
			return domain.ErrUnauthorized
		}
		if ownerRow == nil || !ownerRow.InviteCode.Valid || ownerRow.InviteCode.String != code {
			return domain.ErrInviteCodeNotFound
		}
		if meRow.PairID.Valid {
			return domain.ErrAlreadyPaired
		}
		if ownerRow.PairID.Valid {
			return domain.ErrPartnerAlreadyPair
		}

		// Clear any already-expired requests for either user so UNIQUE constraints stay clean.
		lazilyExpired, err = q.DeleteExpiredPairRequestsForUsers(ctx, []uuid.UUID{meRow.ID, ownerRow.ID})
		if err != nil {
			return err
		}

		meHasReq, err := q.HasActivePairRequestForUser(ctx, meRow.ID)
		if err != nil {
			return err
		}
		if meHasReq {
			return domain.ErrAlreadyHasRequest
		}

		ownerHasReq, err := q.HasActivePairRequestForUser(ctx, ownerRow.ID)
		if err != nil {
			return err
		}
		if ownerHasReq {
			return domain.ErrCodeBusy
		}

		createdReq, err = q.CreatePairRequest(ctx, sqlcgen.CreatePairRequestParams{
			ID:          uuid.New(),
			RequesterID: meRow.ID,
			OwnerID:     ownerRow.ID,
			Code:        code,
			ExpiresAt:   s.now().UTC().Add(s.pairRequestTTL),
		})
		if err != nil {
			return err
		}

		requesterUser = repository.ToDomainUser(*meRow)
		ownerUser = repository.ToDomainUser(*ownerRow)
		return nil
	})
	if err != nil {
		return nil, err
	}

	for _, exp := range lazilyExpired {
		s.notifyPairRequestExpired(ctx, exp)
	}

	// Notify invite code owner via WebSocket + Push.
	s.hub.SendToUser(ownerUser.ID, realtime.NewEvent(realtime.EventPairRequestCreated, map[string]any{
		"request": map[string]any{
			"id":        createdReq.ID,
			"direction": domain.DirectionIncoming,
			"other": map[string]any{
				"id":         requesterUser.ID,
				"name":       requesterUser.Name,
				"avatar_url": s.signer.SignOptionalURL(requesterUser.AvatarKey),
			},
			"created_at": createdReq.CreatedAt.UTC(),
			"expires_at": createdReq.ExpiresAt.UTC(),
		},
	}))

	if ownerUser.PushToken != nil {
		s.pushQ.Enqueue(push.Message{
			UserID:   ownerUser.ID,
			Platform: ownerUser.Platform,
			Token:    *ownerUser.PushToken,
			Title:    "Запрос на соединение",
			Body:     fmt.Sprintf("%s хочет соединиться с тобой", requesterUser.Name),
			Data: map[string]string{
				"type":           realtime.EventPairRequestCreated,
				"request_id":     createdReq.ID.String(),
				"requester_name": requesterUser.Name,
			},
		})
	}

	return &domain.PairRequestView{
		ID:        createdReq.ID,
		Direction: domain.DirectionOutgoing,
		Other: domain.PublicUser{
			ID:        ownerUser.ID,
			Name:      ownerUser.Name,
			AvatarKey: ownerUser.AvatarKey,
		},
		CreatedAt: createdReq.CreatedAt,
		ExpiresAt: createdReq.ExpiresAt,
	}, nil
}

func (s *PairService) GetCurrentPairRequest(ctx context.Context, userID uuid.UUID) (*domain.PairRequestView, error) {
	reqRow, err := s.db.GetActivePairRequestByUser(ctx, userID)
	if err != nil {
		if repository.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("get active pair request: %w", err)
	}

	var otherID uuid.UUID
	var direction domain.RequestDirection
	if reqRow.RequesterID == userID {
		otherID = reqRow.OwnerID
		direction = domain.DirectionOutgoing
	} else {
		otherID = reqRow.RequesterID
		direction = domain.DirectionIncoming
	}

	otherRow, err := s.db.GetUserByID(ctx, otherID)
	if err != nil {
		if repository.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("get request other user: %w", err)
	}
	other := repository.ToDomainUser(otherRow)

	return &domain.PairRequestView{
		ID:        reqRow.ID,
		Direction: direction,
		Other: domain.PublicUser{
			ID:        other.ID,
			Name:      other.Name,
			AvatarKey: other.AvatarKey,
		},
		CreatedAt: reqRow.CreatedAt,
		ExpiresAt: reqRow.ExpiresAt,
	}, nil
}

func (s *PairService) AcceptPairRequest(ctx context.Context, ownerID, requestID uuid.UUID) (*domain.PairState, error) {
	preReq, err := s.db.GetPairRequestByID(ctx, requestID)
	if err != nil {
		if repository.IsNotFound(err) {
			return nil, domain.ErrRequestNotFound
		}
		return nil, fmt.Errorf("get pair request: %w", err)
	}
	if preReq.OwnerID != ownerID || !preReq.ExpiresAt.After(s.now()) {
		return nil, domain.ErrRequestNotFound
	}

	id1, id2 := domain.OrderedUUIDs(preReq.RequesterID, preReq.OwnerID)
	var createdPair domain.Pair
	var requesterUser, ownerUser domain.User

	// Always lock users in ascending UUID order FIRST, then lock the request row to prevent deadlocks.
	err = s.db.InTx(ctx, func(q sqlcgen.Querier) error {
		locked, err := q.LockUsersByIDs(ctx, []uuid.UUID{id1, id2})
		if err != nil {
			return err
		}
		var reqUserRow, ownUserRow *sqlcgen.User
		for i := range locked {
			switch locked[i].ID {
			case preReq.RequesterID:
				reqUserRow = &locked[i]
			case ownerID:
				ownUserRow = &locked[i]
			}
		}
		if ownUserRow == nil {
			return domain.ErrUnauthorized
		}
		if reqUserRow == nil {
			return domain.ErrRequestNotFound
		}

		req, err := q.LockActivePairRequestByIDForOwner(ctx, sqlcgen.LockActivePairRequestByIDForOwnerParams{
			ID:      requestID,
			OwnerID: ownerID,
		})
		if err != nil {
			if repository.IsNotFound(err) {
				return domain.ErrRequestNotFound
			}
			return err
		}

		if ownUserRow.PairID.Valid {
			return domain.ErrAlreadyPaired
		}
		if reqUserRow.PairID.Valid {
			return domain.ErrPartnerAlreadyPair
		}

		pairRow, err := q.CreatePair(ctx, sqlcgen.CreatePairParams{
			ID:        uuid.New(),
			UserAID:   id1,
			UserBID:   id2,
			StartedOn: repository.DateFromPtr(nil), // Starts unset -> streak shows 0
		})
		if err != nil {
			return err
		}

		pairNullUUID := repository.NullUUIDFromPtr(&pairRow.ID)
		if err := q.SetUserPaired(ctx, sqlcgen.SetUserPairedParams{
			ID:     req.RequesterID,
			PairID: pairNullUUID,
		}); err != nil {
			return err
		}
		if err := q.SetUserPaired(ctx, sqlcgen.SetUserPairedParams{
			ID:     req.OwnerID,
			PairID: pairNullUUID,
		}); err != nil {
			return err
		}
		if err := q.DeletePairRequestByID(ctx, req.ID); err != nil {
			return err
		}

		createdPair = repository.ToDomainPair(pairRow)
		requesterUser = repository.ToDomainUser(*reqUserRow)
		requesterUser.PairID = &createdPair.ID
		requesterUser.InviteCode = nil
		ownerUser = repository.ToDomainUser(*ownUserRow)
		ownerUser.PairID = &createdPair.ID
		ownerUser.InviteCode = nil
		return nil
	})
	if err != nil {
		return nil, err
	}

	pairPayload := map[string]any{
		"pair": map[string]any{
			"id":           createdPair.ID,
			"started_on":   nil,
			"connected_at": createdPair.CreatedAt.UTC(),
		},
	}
	s.hub.SendToUser(ownerUser.ID, realtime.NewEvent(realtime.EventPairCreated, pairPayload))
	s.hub.SendToUser(requesterUser.ID, realtime.NewEvent(realtime.EventPairCreated, pairPayload))

	if requesterUser.PushToken != nil {
		s.pushQ.Enqueue(push.Message{
			UserID:     requesterUser.ID,
			Platform:   requesterUser.Platform,
			Token:      *requesterUser.PushToken,
			Title:      "Вы в паре 💞",
			Body:       fmt.Sprintf("Вы соединены с %s 💞", ownerUser.Name),
			WidgetSync: true,
			Data: map[string]string{
				"type":         realtime.EventPairCreated,
				"pair_id":      createdPair.ID.String(),
				"partner_name": ownerUser.Name,
			},
		})
	}

	return &domain.PairState{
		Pair:    createdPair,
		Me:      domain.PairMember{User: ownerUser},
		Partner: domain.PairMember{User: requesterUser},
	}, nil
}

func (s *PairService) DeclinePairRequest(ctx context.Context, ownerID, requestID uuid.UUID) (string, error) {
	preReq, err := s.db.GetPairRequestByID(ctx, requestID)
	if err != nil {
		if repository.IsNotFound(err) {
			return "", domain.ErrRequestNotFound
		}
		return "", fmt.Errorf("get pair request: %w", err)
	}
	if preReq.OwnerID != ownerID || !preReq.ExpiresAt.After(s.now()) {
		return "", domain.ErrRequestNotFound
	}

	id1, id2 := domain.OrderedUUIDs(preReq.RequesterID, preReq.OwnerID)
	var newOwnerCode string
	var requesterUser domain.User

	for attempt := 0; attempt < maxInviteCodeRetries; attempt++ {
		code, err := domain.GenerateInviteCode()
		if err != nil {
			return "", err
		}

		err = s.db.InTx(ctx, func(q sqlcgen.Querier) error {
			locked, err := q.LockUsersByIDs(ctx, []uuid.UUID{id1, id2})
			if err != nil {
				return err
			}
			var reqRow *sqlcgen.User
			for i := range locked {
				if locked[i].ID == preReq.RequesterID {
					reqRow = &locked[i]
				}
			}

			req, err := q.LockActivePairRequestByIDForOwner(ctx, sqlcgen.LockActivePairRequestByIDForOwnerParams{
				ID:      requestID,
				OwnerID: ownerID,
			})
			if err != nil {
				if repository.IsNotFound(err) {
					return domain.ErrRequestNotFound
				}
				return err
			}
			if err := q.DeletePairRequestByID(ctx, req.ID); err != nil {
				return err
			}
			// Per spec 4 & 5.2: declining consumes the invite code and immediately issues a new one.
			if _, err := q.UpdateUserInviteCode(ctx, sqlcgen.UpdateUserInviteCodeParams{
				ID:         ownerID,
				InviteCode: repository.TextFromString(code),
			}); err != nil {
				return err
			}
			if reqRow != nil {
				requesterUser = repository.ToDomainUser(*reqRow)
			}
			return nil
		})
		if err == nil {
			newOwnerCode = code
			break
		}
		if repository.IsUniqueViolation(err) {
			continue
		}
		return "", err
	}
	if newOwnerCode == "" {
		return "", fmt.Errorf("decline pair request exceeded invite code retries")
	}

	s.hub.SendToUser(preReq.RequesterID, realtime.NewEvent(realtime.EventPairRequestDeclined, map[string]any{
		"request_id": requestID,
	}))
	if requesterUser.PushToken != nil {
		s.pushQ.Enqueue(push.Message{
			UserID:   requesterUser.ID,
			Platform: requesterUser.Platform,
			Token:    *requesterUser.PushToken,
			Title:    "Запрос отклонён",
			Body:     "Партнёр отклонил запрос на соединение",
			Data: map[string]string{
				"type":       realtime.EventPairRequestDeclined,
				"request_id": requestID.String(),
			},
		})
	}

	return newOwnerCode, nil
}

func (s *PairService) CancelPairRequest(ctx context.Context, requesterID, requestID uuid.UUID) error {
	preReq, err := s.db.GetPairRequestByID(ctx, requestID)
	if err != nil {
		if repository.IsNotFound(err) {
			return domain.ErrRequestNotFound
		}
		return fmt.Errorf("get pair request: %w", err)
	}
	if preReq.RequesterID != requesterID || !preReq.ExpiresAt.After(s.now()) {
		return domain.ErrRequestNotFound
	}

	id1, id2 := domain.OrderedUUIDs(preReq.RequesterID, preReq.OwnerID)
	err = s.db.InTx(ctx, func(q sqlcgen.Querier) error {
		if _, err := q.LockUsersByIDs(ctx, []uuid.UUID{id1, id2}); err != nil {
			return err
		}
		req, err := q.LockActivePairRequestByIDForRequester(ctx, sqlcgen.LockActivePairRequestByIDForRequesterParams{
			ID:          requestID,
			RequesterID: requesterID,
		})
		if err != nil {
			if repository.IsNotFound(err) {
				return domain.ErrRequestNotFound
			}
			return err
		}
		// Per spec 4 & 5.2: cancelling does NOT consume the owner's invite code.
		return q.DeletePairRequestByID(ctx, req.ID)
	})
	if err != nil {
		return err
	}

	s.hub.SendToUser(preReq.OwnerID, realtime.NewEvent(realtime.EventPairRequestCancelled, map[string]any{
		"request_id": requestID,
	}))
	return nil
}

func (s *PairService) GetPairState(ctx context.Context, userID uuid.UUID) (*domain.PairState, error) {
	meRow, err := s.db.GetUserByID(ctx, userID)
	if err != nil {
		if repository.IsNotFound(err) {
			return nil, domain.ErrUnauthorized
		}
		return nil, fmt.Errorf("get user: %w", err)
	}
	if !meRow.PairID.Valid {
		return nil, domain.ErrNotPaired
	}

	pairRow, err := s.db.GetPairByID(ctx, meRow.PairID.UUID)
	if err != nil {
		if repository.IsNotFound(err) {
			return nil, domain.ErrNotPaired
		}
		return nil, fmt.Errorf("get pair: %w", err)
	}
	pair := repository.ToDomainPair(pairRow)
	partnerID := pair.PartnerID(userID)

	partnerRow, err := s.db.GetUserByID(ctx, partnerID)
	if err != nil {
		return nil, fmt.Errorf("get partner: %w", err)
	}

	moodRows, err := s.db.ListMoodsByUsers(ctx, []uuid.UUID{userID, partnerID})
	if err != nil {
		return nil, fmt.Errorf("list moods: %w", err)
	}
	moodByUser := make(map[uuid.UUID]*domain.Mood, len(moodRows))
	for _, mr := range moodRows {
		dm := repository.ToDomainMood(mr)
		moodByUser[dm.UserID] = &dm
	}

	momentRows, err := s.db.ListMomentsByPair(ctx, pair.ID)
	if err != nil {
		return nil, fmt.Errorf("list moments: %w", err)
	}
	reactionRows, err := s.db.ListReactionsByPair(ctx, pair.ID)
	if err != nil {
		return nil, fmt.Errorf("list reactions: %w", err)
	}
	reactionByMoment := make(map[uuid.UUID]*domain.Reaction, len(reactionRows))
	for _, rr := range reactionRows {
		dr := repository.ToDomainReaction(rr)
		reactionByMoment[dr.MomentID] = &dr
	}

	var myMoment, partnerMoment *domain.Moment
	for _, m := range momentRows {
		dm := repository.ToDomainMoment(m, reactionByMoment[m.ID])
		if dm.SenderID == userID {
			myMoment = &dm
		} else {
			partnerMoment = &dm
		}
	}

	return &domain.PairState{
		Pair: pair,
		Me: domain.PairMember{
			User: repository.ToDomainUser(meRow),
			Mood: moodByUser[userID],
		},
		Partner: domain.PairMember{
			User: repository.ToDomainUser(partnerRow),
			Mood: moodByUser[partnerID],
		},
		MyMoment:      myMoment,
		PartnerMoment: partnerMoment,
	}, nil
}

func (s *PairService) UpdateStartedOn(ctx context.Context, userID uuid.UUID, startedOnStr *string) (*domain.Pair, error) {
	meRow, err := s.db.GetUserByID(ctx, userID)
	if err != nil {
		if repository.IsNotFound(err) {
			return nil, domain.ErrUnauthorized
		}
		return nil, fmt.Errorf("get user: %w", err)
	}
	if !meRow.PairID.Valid {
		return nil, domain.ErrNotPaired
	}

	var parsedDate *time.Time
	if startedOnStr != nil {
		d, err := domain.ValidateStartedOn(*startedOnStr, s.now(), meRow.Timezone)
		if err != nil {
			return nil, err
		}
		parsedDate = &d
	}

	var updatedPair domain.Pair
	err = s.db.InTx(ctx, func(q sqlcgen.Querier) error {
		u, err := q.LockUserByID(ctx, userID)
		if err != nil {
			return err
		}
		if !u.PairID.Valid {
			return domain.ErrNotPaired
		}
		p, err := q.UpdatePairStartedOn(ctx, sqlcgen.UpdatePairStartedOnParams{
			ID:        u.PairID.UUID,
			StartedOn: repository.DateFromPtr(parsedDate),
		})
		if err != nil {
			if repository.IsNotFound(err) {
				return domain.ErrNotPaired
			}
			return err
		}
		updatedPair = repository.ToDomainPair(p)
		return nil
	})
	if err != nil {
		return nil, err
	}

	var startedOnValue any
	if updatedPair.StartedOn != nil {
		startedOnValue = updatedPair.StartedOn.Format("2006-01-02")
	}

	partnerID := updatedPair.PartnerID(userID)
	s.hub.SendToUser(partnerID, realtime.NewEvent(realtime.EventPairUpdated, map[string]any{
		"pair": map[string]any{
			"id":           updatedPair.ID,
			"started_on":   startedOnValue,
			"connected_at": updatedPair.CreatedAt.UTC(),
		},
	}))

	if partnerRow, err := s.db.GetUserByID(ctx, partnerID); err == nil && partnerRow.PushToken.Valid {
		s.pushQ.Enqueue(push.Message{
			UserID:     partnerRow.ID,
			Platform:   repository.ToDomainPlatform(partnerRow.Platform),
			Token:      partnerRow.PushToken.String,
			Title:      "Дата отношений обновлена 🔥",
			Body:       fmt.Sprintf("%s изменил(а) дату начала отношений", meRow.Name),
			WidgetSync: true,
			Data: map[string]string{
				"type": realtime.EventPairUpdated,
			},
		})
	}

	return &updatedPair, nil
}

func (s *PairService) Unpair(ctx context.Context, userID uuid.UUID) (string, error) {
	mePre, err := s.db.GetUserByID(ctx, userID)
	if err != nil {
		if repository.IsNotFound(err) {
			return "", domain.ErrUnauthorized
		}
		return "", fmt.Errorf("get user: %w", err)
	}
	if !mePre.PairID.Valid {
		return "", domain.ErrNotPaired
	}
	pairPre, err := s.db.GetPairByID(ctx, mePre.PairID.UUID)
	if err != nil {
		if repository.IsNotFound(err) {
			return "", domain.ErrNotPaired
		}
		return "", fmt.Errorf("get pair: %w", err)
	}
	partnerID := repository.ToDomainPair(pairPre).PartnerID(userID)
	id1, id2 := domain.OrderedUUIDs(userID, partnerID)

	var myCode, partnerCode string
	var mediaKeys []string
	var meUser, partnerUser domain.User

	for attempt := 0; attempt < maxInviteCodeRetries; attempt++ {
		c1, err := domain.GenerateInviteCode()
		if err != nil {
			return "", err
		}
		c2, err := domain.GenerateInviteCode()
		if err != nil {
			return "", err
		}
		if c1 == c2 {
			continue
		}

		mediaKeys = nil
		err = s.db.InTx(ctx, func(q sqlcgen.Querier) error {
			locked, err := q.LockUsersByIDs(ctx, []uuid.UUID{id1, id2})
			if err != nil {
				return err
			}
			var meRow, partnerRow *sqlcgen.User
			for i := range locked {
				switch locked[i].ID {
				case userID:
					meRow = &locked[i]
				case partnerID:
					partnerRow = &locked[i]
				}
			}
			if meRow == nil || !meRow.PairID.Valid || meRow.PairID.UUID != pairPre.ID {
				return domain.ErrNotPaired
			}
			meUser = repository.ToDomainUser(*meRow)
			if partnerRow != nil {
				partnerUser = repository.ToDomainUser(*partnerRow)
			}

			moments, err := q.ListMomentsByPair(ctx, pairPre.ID)
			if err != nil {
				return err
			}
			for _, m := range moments {
				if m.ImageKey.Valid {
					mediaKeys = append(mediaKeys, m.ImageKey.String)
				}
				if m.ThumbKey.Valid {
					mediaKeys = append(mediaKeys, m.ThumbKey.String)
				}
			}

			if err := q.DeletePair(ctx, pairPre.ID); err != nil {
				return err
			}
			if err := q.DeleteMoodsByUsers(ctx, []uuid.UUID{userID, partnerID}); err != nil {
				return err
			}
			if err := q.SetUserUnpaired(ctx, sqlcgen.SetUserUnpairedParams{
				ID:         userID,
				InviteCode: repository.TextFromString(c1),
			}); err != nil {
				return err
			}
			if partnerRow != nil {
				if err := q.SetUserUnpaired(ctx, sqlcgen.SetUserUnpairedParams{
					ID:         partnerID,
					InviteCode: repository.TextFromString(c2),
				}); err != nil {
					return err
				}
			}
			return nil
		})
		if err == nil {
			myCode = c1
			partnerCode = c2
			break
		}
		if repository.IsUniqueViolation(err) {
			continue
		}
		return "", err
	}
	if myCode == "" {
		return "", fmt.Errorf("unpair exceeded invite code retries")
	}

	if len(mediaKeys) > 0 {
		if delErr := s.storage.Delete(ctx, mediaKeys...); delErr != nil {
			s.log.Warn("failed to delete pair media after unpair", "err", delErr)
		}
	}

	if partnerUser.ID != uuid.Nil {
		s.hub.SendToUser(partnerUser.ID, realtime.NewEvent(realtime.EventPairEnded, map[string]any{
			"invite_code": domain.FormatInviteCode(partnerCode),
			"reason":      "unpaired",
		}))
		if partnerUser.PushToken != nil {
			s.pushQ.Enqueue(push.Message{
				UserID:     partnerUser.ID,
				Platform:   partnerUser.Platform,
				Token:      *partnerUser.PushToken,
				Title:      "Связь разорвана",
				Body:       fmt.Sprintf("%s разорвал(а) связь", meUser.Name),
				WidgetSync: true,
				Data: map[string]string{
					"type": realtime.EventPairEnded,
				},
			})
		}
	}

	return myCode, nil
}

func (s *PairService) GetWidgetState(ctx context.Context, userID uuid.UUID) (*domain.WidgetState, error) {
	meRow, err := s.db.GetUserByID(ctx, userID)
	if err != nil {
		if repository.IsNotFound(err) {
			return nil, domain.ErrUnauthorized
		}
		return nil, fmt.Errorf("get user: %w", err)
	}
	if !meRow.PairID.Valid {
		return &domain.WidgetState{Paired: false}, nil
	}

	pairRow, err := s.db.GetPairByID(ctx, meRow.PairID.UUID)
	if err != nil {
		if repository.IsNotFound(err) {
			return &domain.WidgetState{Paired: false}, nil
		}
		return nil, fmt.Errorf("get pair: %w", err)
	}
	pair := repository.ToDomainPair(pairRow)
	partnerID := pair.PartnerID(userID)

	partnerRow, err := s.db.GetUserByID(ctx, partnerID)
	if err != nil {
		return nil, fmt.Errorf("get partner: %w", err)
	}

	var partnerMood *domain.Mood
	if mr, err := s.db.GetMoodByUser(ctx, partnerID); err == nil {
		dm := repository.ToDomainMood(mr)
		partnerMood = &dm
	} else if !repository.IsNotFound(err) {
		return nil, fmt.Errorf("get partner mood: %w", err)
	}

	var partnerMoment *domain.Moment
	if mRow, err := s.db.GetMomentByPairAndSender(ctx, sqlcgen.GetMomentByPairAndSenderParams{
		PairID:   pair.ID,
		SenderID: partnerID,
	}); err == nil {
		var react *domain.Reaction
		if rRow, err := s.db.GetReactionByMoment(ctx, mRow.ID); err == nil {
			dr := repository.ToDomainReaction(rRow)
			react = &dr
		}
		dm := repository.ToDomainMoment(mRow, react)
		partnerMoment = &dm
	} else if !repository.IsNotFound(err) {
		return nil, fmt.Errorf("get partner moment: %w", err)
	}

	return &domain.WidgetState{
		Paired:    true,
		StartedOn: pair.StartedOn,
		Partner: &domain.PairMember{
			User: repository.ToDomainUser(partnerRow),
			Mood: partnerMood,
		},
		PartnerMoment: partnerMoment,
	}, nil
}

func (s *PairService) ExpirePairRequests(ctx context.Context) (int, error) {
	expired, err := s.db.DeleteExpiredPairRequests(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete expired pair requests: %w", err)
	}
	for _, req := range expired {
		s.notifyPairRequestExpired(ctx, req)
	}
	return len(expired), nil
}

func (s *PairService) notifyPairRequestExpired(ctx context.Context, req sqlcgen.PairRequest) {
	payload := map[string]any{
		"request_id": req.ID,
	}
	s.hub.SendToUser(req.RequesterID, realtime.NewEvent(realtime.EventPairRequestExpired, payload))
	s.hub.SendToUser(req.OwnerID, realtime.NewEvent(realtime.EventPairRequestExpired, payload))

	if reqUser, err := s.db.GetUserByID(ctx, req.RequesterID); err == nil && reqUser.PushToken.Valid {
		s.pushQ.Enqueue(push.Message{
			UserID:   reqUser.ID,
			Platform: repository.ToDomainPlatform(reqUser.Platform),
			Token:    reqUser.PushToken.String,
			Title:    "Запрос истёк",
			Body:     "Партнёр не успел подтвердить запрос за 24 часа",
			Data: map[string]string{
				"type":       realtime.EventPairRequestExpired,
				"request_id": req.ID.String(),
			},
		})
	}
}
