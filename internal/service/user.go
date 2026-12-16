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

const maxInviteCodeRetries = 5

type UserState string

const (
	UserStateUnpaired        UserState = "unpaired"
	UserStateWaitingApproval UserState = "waiting_approval"
	UserStateIncomingRequest UserState = "incoming_request"
	UserStatePaired          UserState = "paired"
)

type RegisterInput struct {
	Name      string
	Platform  domain.Platform
	Timezone  string
	PushToken *string
}

type RegisterResult struct {
	Token      string
	User       domain.User
	InviteCode string
}

type MeState struct {
	User        domain.User
	State       UserState
	PairRequest *domain.PairRequestView
}

type UpdateProfileInput struct {
	Name     *string
	Timezone *string
}

type UserService struct {
	log     *slog.Logger
	db      repository.DB
	storage media.Storage
	signer  *media.Signer
	hub     realtime.Publisher
	pushQ   push.Dispatcher
}

func NewUserService(
	log *slog.Logger,
	db repository.DB,
	storage media.Storage,
	signer *media.Signer,
	hub realtime.Publisher,
	pushQ push.Dispatcher,
) *UserService {
	return &UserService{
		log:     log,
		db:      db,
		storage: storage,
		signer:  signer,
		hub:     hub,
		pushQ:   pushQ,
	}
}

func (s *UserService) Register(ctx context.Context, in RegisterInput) (*RegisterResult, error) {
	name, err := domain.ValidateName(in.Name)
	if err != nil {
		return nil, err
	}
	if !in.Platform.IsValid() {
		return nil, domain.NewValidationError("platform must be 'ios' or 'android'")
	}
	tz, err := domain.ValidateTimezone(in.Timezone)
	if err != nil {
		return nil, err
	}
	if in.PushToken != nil && len(*in.PushToken) > 512 {
		return nil, domain.NewValidationError("push_token is too long")
	}

	rawToken, tokenHash, err := domain.GenerateDeviceToken()
	if err != nil {
		return nil, err
	}

	userID := uuid.New()
	var created sqlcgen.User
	var code string

	for attempt := 0; attempt < maxInviteCodeRetries; attempt++ {
		code, err = domain.GenerateInviteCode()
		if err != nil {
			return nil, err
		}
		created, err = s.db.CreateUser(ctx, sqlcgen.CreateUserParams{
			ID:         userID,
			Name:       name,
			TokenHash:  tokenHash,
			InviteCode: repository.TextFromString(code),
			Platform:   repository.ToSQLPlatform(in.Platform),
			PushToken:  repository.TextFromPtr(in.PushToken),
			Timezone:   tz,
		})
		if err == nil {
			break
		}
		if repository.IsUniqueViolation(err) {
			continue
		}
		return nil, fmt.Errorf("create user: %w", err)
	}
	if err != nil {
		return nil, fmt.Errorf("create user after invite code retries: %w", err)
	}

	return &RegisterResult{
		Token:      rawToken,
		User:       repository.ToDomainUser(created),
		InviteCode: code,
	}, nil
}

func (s *UserService) AuthenticateToken(ctx context.Context, tokenHash []byte) (*domain.User, error) {
	u, err := s.db.GetUserByTokenHash(ctx, tokenHash)
	if err != nil {
		if repository.IsNotFound(err) {
			return nil, domain.ErrUnauthorized
		}
		return nil, fmt.Errorf("get user by token: %w", err)
	}
	du := repository.ToDomainUser(u)
	return &du, nil
}

func (s *UserService) TouchLastSeen(_ context.Context, userID uuid.UUID) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := s.db.TouchUserLastSeen(ctx, userID); err != nil {
			s.log.Debug("touch last_seen_at failed", "user_id", userID, "err", err)
		}
	}()
}

func (s *UserService) GetMe(ctx context.Context, userID uuid.UUID) (*MeState, error) {
	u, err := s.db.GetUserByID(ctx, userID)
	if err != nil {
		if repository.IsNotFound(err) {
			return nil, domain.ErrUnauthorized
		}
		return nil, fmt.Errorf("get user: %w", err)
	}
	du := repository.ToDomainUser(u)

	if du.PairID != nil {
		return &MeState{
			User:  du,
			State: UserStatePaired,
		}, nil
	}

	reqRow, err := s.db.GetActivePairRequestByUser(ctx, userID)
	if err != nil {
		if repository.IsNotFound(err) {
			return &MeState{
				User:  du,
				State: UserStateUnpaired,
			}, nil
		}
		return nil, fmt.Errorf("get active pair request: %w", err)
	}

	var otherID uuid.UUID
	var direction domain.RequestDirection
	var state UserState
	if reqRow.RequesterID == userID {
		otherID = reqRow.OwnerID
		direction = domain.DirectionOutgoing
		state = UserStateWaitingApproval
	} else {
		otherID = reqRow.RequesterID
		direction = domain.DirectionIncoming
		state = UserStateIncomingRequest
	}

	otherRow, err := s.db.GetUserByID(ctx, otherID)
	if err != nil {
		if repository.IsNotFound(err) {
			return &MeState{User: du, State: UserStateUnpaired}, nil
		}
		return nil, fmt.Errorf("get pair request counterpart: %w", err)
	}
	other := repository.ToDomainUser(otherRow)

	return &MeState{
		User:  du,
		State: state,
		PairRequest: &domain.PairRequestView{
			ID:        reqRow.ID,
			Direction: direction,
			Other: domain.PublicUser{
				ID:        other.ID,
				Name:      other.Name,
				AvatarKey: other.AvatarKey,
			},
			CreatedAt: reqRow.CreatedAt,
			ExpiresAt: reqRow.ExpiresAt,
		},
	}, nil
}

func (s *UserService) UpdateProfile(ctx context.Context, userID uuid.UUID, in UpdateProfileInput) (*domain.User, error) {
	if in.Name == nil && in.Timezone == nil {
		return nil, domain.NewValidationError("at least one of name or timezone must be provided")
	}

	cur, err := s.db.GetUserByID(ctx, userID)
	if err != nil {
		if repository.IsNotFound(err) {
			return nil, domain.ErrUnauthorized
		}
		return nil, fmt.Errorf("get user: %w", err)
	}

	newName := cur.Name
	if in.Name != nil {
		validated, err := domain.ValidateName(*in.Name)
		if err != nil {
			return nil, err
		}
		newName = validated
	}

	newTZ := cur.Timezone
	if in.Timezone != nil {
		validated, err := domain.ValidateTimezone(*in.Timezone)
		if err != nil {
			return nil, err
		}
		newTZ = validated
	}

	updated, err := s.db.UpdateUserProfile(ctx, sqlcgen.UpdateUserProfileParams{
		ID:       userID,
		Name:     newName,
		Timezone: newTZ,
	})
	if err != nil {
		return nil, fmt.Errorf("update user profile: %w", err)
	}
	du := repository.ToDomainUser(updated)
	s.notifyPartnerProfileUpdated(ctx, du)
	return &du, nil
}

func (s *UserService) UploadAvatar(ctx context.Context, userID uuid.UUID, rawBytes []byte) (*domain.User, error) {
	processed, err := media.ProcessAvatarImage(rawBytes)
	if err != nil {
		return nil, err
	}

	newKey := fmt.Sprintf("avatars/%s/%s.jpg", userID.String(), uuid.NewString())
	if err := s.storage.Put(ctx, newKey, processed.JPEG); err != nil {
		return nil, fmt.Errorf("store avatar: %w", err)
	}

	var updated sqlcgen.User
	var oldKey string
	err = s.db.InTx(ctx, func(q sqlcgen.Querier) error {
		cur, err := q.LockUserByID(ctx, userID)
		if err != nil {
			if repository.IsNotFound(err) {
				return domain.ErrUnauthorized
			}
			return err
		}
		if cur.AvatarKey.Valid {
			oldKey = cur.AvatarKey.String
		}
		updated, err = q.UpdateUserAvatar(ctx, sqlcgen.UpdateUserAvatarParams{
			ID:        userID,
			AvatarKey: repository.TextFromString(newKey),
		})
		return err
	})
	if err != nil {
		_ = s.storage.Delete(ctx, newKey)
		return nil, err
	}

	if oldKey != "" && oldKey != newKey {
		if delErr := s.storage.Delete(ctx, oldKey); delErr != nil {
			s.log.Warn("failed to delete old avatar", "key", oldKey, "err", delErr)
		}
	}

	du := repository.ToDomainUser(updated)
	s.notifyPartnerProfileUpdated(ctx, du)
	return &du, nil
}

func (s *UserService) DeleteAvatar(ctx context.Context, userID uuid.UUID) (*domain.User, error) {
	var updated sqlcgen.User
	var oldKey string
	err := s.db.InTx(ctx, func(q sqlcgen.Querier) error {
		cur, err := q.LockUserByID(ctx, userID)
		if err != nil {
			if repository.IsNotFound(err) {
				return domain.ErrUnauthorized
			}
			return err
		}
		if cur.AvatarKey.Valid {
			oldKey = cur.AvatarKey.String
		}
		updated, err = q.UpdateUserAvatar(ctx, sqlcgen.UpdateUserAvatarParams{
			ID:        userID,
			AvatarKey: repository.TextFromPtr(nil),
		})
		return err
	})
	if err != nil {
		return nil, err
	}

	if oldKey != "" {
		if delErr := s.storage.Delete(ctx, oldKey); delErr != nil {
			s.log.Warn("failed to delete avatar", "key", oldKey, "err", delErr)
		}
	}

	du := repository.ToDomainUser(updated)
	s.notifyPartnerProfileUpdated(ctx, du)
	return &du, nil
}

func (s *UserService) UpdatePushToken(ctx context.Context, userID uuid.UUID, token string, platform domain.Platform) error {
	if !platform.IsValid() {
		return domain.NewValidationError("platform must be 'ios' or 'android'")
	}
	if len(token) == 0 || len(token) > 512 {
		return domain.NewValidationError("push_token must be between 1 and 512 characters")
	}
	return s.db.UpdateUserPushToken(ctx, sqlcgen.UpdateUserPushTokenParams{
		ID:        userID,
		PushToken: repository.TextFromString(token),
		Platform:  repository.ToSQLPlatform(platform),
	})
}

func (s *UserService) ClearPushToken(ctx context.Context, userID uuid.UUID, token string) {
	if err := s.db.ClearUserPushToken(ctx, sqlcgen.ClearUserPushTokenParams{
		ID:        userID,
		PushToken: repository.TextFromString(token),
	}); err != nil {
		s.log.Warn("clear invalid push token failed", "user_id", userID, "err", err)
	}
}

func (s *UserService) DeleteAccount(ctx context.Context, userID uuid.UUID) error {
	for attempt := 0; attempt < maxInviteCodeRetries; attempt++ {
		meRow, err := s.db.GetUserByID(ctx, userID)
		if err != nil {
			if repository.IsNotFound(err) {
				return domain.ErrUnauthorized
			}
			return fmt.Errorf("get user for delete: %w", err)
		}

		if meRow.PairID.Valid {
			pairRow, err := s.db.GetPairByID(ctx, meRow.PairID.UUID)
			if err != nil {
				if repository.IsNotFound(err) {
					continue // Pair disappeared concurrently; retry loop.
				}
				return fmt.Errorf("get pair for delete: %w", err)
			}
			partnerID := repository.ToDomainPair(pairRow).PartnerID(userID)
			done, err := s.deletePairedAccount(ctx, userID, partnerID, pairRow.ID)
			if err != nil {
				return err
			}
			if done {
				return nil
			}
			continue
		}

		done, err := s.deleteUnpairedAccount(ctx, userID)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
	}
	return fmt.Errorf("delete account exceeded concurrent retry limit")
}

func (s *UserService) deletePairedAccount(ctx context.Context, userID, partnerID, expectedPairID uuid.UUID) (bool, error) {
	var mediaKeys []string
	var meUser, partnerUser domain.User
	var newPartnerCode string
	var stateChanged bool

	id1, id2 := domain.OrderedUUIDs(userID, partnerID)
	err := s.db.InTx(ctx, func(q sqlcgen.Querier) error {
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
		if meRow == nil {
			return domain.ErrUnauthorized
		}
		if !meRow.PairID.Valid || meRow.PairID.UUID != expectedPairID || partnerRow == nil {
			stateChanged = true
			return nil
		}

		meUser = repository.ToDomainUser(*meRow)
		partnerUser = repository.ToDomainUser(*partnerRow)

		moments, err := q.ListMomentsByPair(ctx, expectedPairID)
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
		if meRow.AvatarKey.Valid {
			mediaKeys = append(mediaKeys, meRow.AvatarKey.String)
		}

		if err := q.DeletePair(ctx, expectedPairID); err != nil {
			return err
		}
		if err := q.DeleteMoodsByUsers(ctx, []uuid.UUID{userID, partnerID}); err != nil {
			return err
		}

		newPartnerCode, err = domain.GenerateInviteCode()
		if err != nil {
			return err
		}
		if err := q.SetUserUnpaired(ctx, sqlcgen.SetUserUnpairedParams{
			ID:         partnerID,
			InviteCode: repository.TextFromString(newPartnerCode),
		}); err != nil {
			return err
		}

		return q.DeleteUser(ctx, userID)
	})
	if err != nil {
		if repository.IsUniqueViolation(err) {
			return false, nil
		}
		return false, err
	}
	if stateChanged {
		return false, nil
	}

	if len(mediaKeys) > 0 {
		if delErr := s.storage.Delete(ctx, mediaKeys...); delErr != nil {
			s.log.Warn("failed to delete files on account deletion", "err", delErr)
		}
	}

	s.hub.SendToUser(partnerUser.ID, realtime.NewEvent(realtime.EventPairEnded, map[string]any{
		"invite_code": domain.FormatInviteCode(newPartnerCode),
		"reason":      "partner_deleted",
	}))
	if partnerUser.PushToken != nil {
		s.pushQ.Enqueue(push.Message{
			UserID:     partnerUser.ID,
			Platform:   partnerUser.Platform,
			Token:      *partnerUser.PushToken,
			Title:      "Связь завершена",
			Body:       fmt.Sprintf("%s удалил(а) аккаунт", meUser.Name),
			WidgetSync: true,
			Data: map[string]string{
				"type": realtime.EventPairEnded,
			},
		})
	}
	return true, nil
}

func (s *UserService) deleteUnpairedAccount(ctx context.Context, userID uuid.UUID) (bool, error) {
	var avatarKey string
	var cancelledReqs []sqlcgen.PairRequest
	var stateChanged bool

	err := s.db.InTx(ctx, func(q sqlcgen.Querier) error {
		meRow, err := q.LockUserByID(ctx, userID)
		if err != nil {
			if repository.IsNotFound(err) {
				return domain.ErrUnauthorized
			}
			return err
		}
		if meRow.PairID.Valid {
			stateChanged = true
			return nil
		}
		if meRow.AvatarKey.Valid {
			avatarKey = meRow.AvatarKey.String
		}
		cancelledReqs, err = q.DeletePairRequestsByUser(ctx, userID)
		if err != nil {
			return err
		}
		return q.DeleteUser(ctx, userID)
	})
	if err != nil {
		return false, err
	}
	if stateChanged {
		return false, nil
	}

	if avatarKey != "" {
		if delErr := s.storage.Delete(ctx, avatarKey); delErr != nil {
			s.log.Warn("failed to delete avatar on account deletion", "key", avatarKey, "err", delErr)
		}
	}

	now := time.Now()
	for _, req := range cancelledReqs {
		if !req.ExpiresAt.After(now) {
			continue
		}
		otherID := req.OwnerID
		if req.OwnerID == userID {
			otherID = req.RequesterID
		}
		s.hub.SendToUser(otherID, realtime.NewEvent(realtime.EventPairRequestCancelled, map[string]any{
			"request_id": req.ID,
		}))
	}
	return true, nil
}

func (s *UserService) notifyPartnerProfileUpdated(ctx context.Context, user domain.User) {
	if user.PairID == nil {
		return
	}
	pairRow, err := s.db.GetPairByID(ctx, *user.PairID)
	if err != nil {
		return
	}
	partnerID := repository.ToDomainPair(pairRow).PartnerID(user.ID)
	s.hub.SendToUser(partnerID, realtime.NewEvent(realtime.EventPartnerUpdated, map[string]any{
		"id":         user.ID,
		"name":       user.Name,
		"avatar_url": s.signer.SignOptionalURL(user.AvatarKey),
	}))
	if partnerRow, err := s.db.GetUserByID(ctx, partnerID); err == nil && partnerRow.PushToken.Valid {
		s.pushQ.Enqueue(push.Message{
			UserID:     partnerRow.ID,
			Platform:   repository.ToDomainPlatform(partnerRow.Platform),
			Token:      partnerRow.PushToken.String,
			WidgetSync: true,
			Data: map[string]string{
				"type": realtime.EventPartnerUpdated,
			},
		})
	}
}
