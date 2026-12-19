package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/theYernar/nuri-backend/internal/domain"
	httpapi "github.com/theYernar/nuri-backend/internal/http"
	"github.com/theYernar/nuri-backend/internal/http/handler"
	"github.com/theYernar/nuri-backend/internal/media"
	"github.com/theYernar/nuri-backend/internal/push"
	"github.com/theYernar/nuri-backend/internal/realtime"
	"github.com/theYernar/nuri-backend/internal/repository/sqlcgen"
	"github.com/theYernar/nuri-backend/internal/service"
)

// --- In-memory transactional DB implementing repository.DB ---

type reactionNotificationKey struct {
	MomentID  uuid.UUID
	ReactorID uuid.UUID
	Emoji     string
}

type memState struct {
	users                 map[uuid.UUID]sqlcgen.User
	pairs                 map[uuid.UUID]sqlcgen.Pair
	pairRequests          map[uuid.UUID]sqlcgen.PairRequest
	moments               map[uuid.UUID]sqlcgen.Moment
	reactions             map[uuid.UUID]sqlcgen.Reaction
	reactionNotifications map[reactionNotificationKey]struct{}
	moods                 map[uuid.UUID]sqlcgen.Mood
}

func newMemState() *memState {
	return &memState{
		users:                 make(map[uuid.UUID]sqlcgen.User),
		pairs:                 make(map[uuid.UUID]sqlcgen.Pair),
		pairRequests:          make(map[uuid.UUID]sqlcgen.PairRequest),
		moments:               make(map[uuid.UUID]sqlcgen.Moment),
		reactions:             make(map[uuid.UUID]sqlcgen.Reaction),
		reactionNotifications: make(map[reactionNotificationKey]struct{}),
		moods:                 make(map[uuid.UUID]sqlcgen.Mood),
	}
}

func (s *memState) clone() *memState {
	c := newMemState()
	for k, v := range s.users {
		c.users[k] = v
	}
	for k, v := range s.pairs {
		c.pairs[k] = v
	}
	for k, v := range s.pairRequests {
		c.pairRequests[k] = v
	}
	for k, v := range s.moments {
		c.moments[k] = v
	}
	for k, v := range s.reactions {
		c.reactions[k] = v
	}
	for k, v := range s.reactionNotifications {
		c.reactionNotifications[k] = v
	}
	for k, v := range s.moods {
		c.moods[k] = v
	}
	return c
}

type memDB struct {
	mu    sync.Mutex
	state *memState
}

func newMemDB() *memDB {
	return &memDB{state: newMemState()}
}

func (d *memDB) Ping(context.Context) error { return nil }

func (d *memDB) InTx(_ context.Context, fn func(q sqlcgen.Querier) error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	snap := d.state.clone()
	q := &memQuerier{st: snap}
	if err := fn(q); err != nil {
		return err
	}
	d.state = snap
	return nil
}

func (d *memDB) withRead(fn func(q *memQuerier)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	fn(&memQuerier{st: d.state})
}

type memQuerier struct {
	st *memState
}

// Implement repository.DB by forwarding non-tx Querier methods through mutex.
func (d *memDB) ClearUserPushToken(ctx context.Context, arg sqlcgen.ClearUserPushTokenParams) error {
	var err error
	d.withRead(func(q *memQuerier) { err = q.ClearUserPushToken(ctx, arg) })
	return err
}
func (d *memDB) CreateMoment(ctx context.Context, arg sqlcgen.CreateMomentParams) (sqlcgen.Moment, error) {
	var res sqlcgen.Moment
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.CreateMoment(ctx, arg) })
	return res, err
}
func (d *memDB) CreatePair(ctx context.Context, arg sqlcgen.CreatePairParams) (sqlcgen.Pair, error) {
	var res sqlcgen.Pair
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.CreatePair(ctx, arg) })
	return res, err
}
func (d *memDB) CreatePairRequest(ctx context.Context, arg sqlcgen.CreatePairRequestParams) (sqlcgen.PairRequest, error) {
	var res sqlcgen.PairRequest
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.CreatePairRequest(ctx, arg) })
	return res, err
}
func (d *memDB) CreateUser(ctx context.Context, arg sqlcgen.CreateUserParams) (sqlcgen.User, error) {
	var res sqlcgen.User
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.CreateUser(ctx, arg) })
	return res, err
}
func (d *memDB) DeleteExpiredPairRequests(ctx context.Context) ([]sqlcgen.PairRequest, error) {
	var res []sqlcgen.PairRequest
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.DeleteExpiredPairRequests(ctx) })
	return res, err
}
func (d *memDB) DeleteExpiredPairRequestsForUsers(ctx context.Context, ids []uuid.UUID) ([]sqlcgen.PairRequest, error) {
	var res []sqlcgen.PairRequest
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.DeleteExpiredPairRequestsForUsers(ctx, ids) })
	return res, err
}
func (d *memDB) DeleteInactiveUnpairedUsers(ctx context.Context, t time.Time) ([]sqlcgen.DeleteInactiveUnpairedUsersRow, error) {
	var res []sqlcgen.DeleteInactiveUnpairedUsersRow
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.DeleteInactiveUnpairedUsers(ctx, t) })
	return res, err
}
func (d *memDB) DeleteIncomingPairRequestByOwner(ctx context.Context, ownerID uuid.UUID) ([]sqlcgen.PairRequest, error) {
	var res []sqlcgen.PairRequest
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.DeleteIncomingPairRequestByOwner(ctx, ownerID) })
	return res, err
}
func (d *memDB) DeleteMomentByPairAndSender(ctx context.Context, arg sqlcgen.DeleteMomentByPairAndSenderParams) ([]sqlcgen.DeleteMomentByPairAndSenderRow, error) {
	var res []sqlcgen.DeleteMomentByPairAndSenderRow
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.DeleteMomentByPairAndSender(ctx, arg) })
	return res, err
}
func (d *memDB) DeleteMood(ctx context.Context, userID uuid.UUID) error {
	var err error
	d.withRead(func(q *memQuerier) { err = q.DeleteMood(ctx, userID) })
	return err
}
func (d *memDB) DeleteMoodsByUsers(ctx context.Context, ids []uuid.UUID) error {
	var err error
	d.withRead(func(q *memQuerier) { err = q.DeleteMoodsByUsers(ctx, ids) })
	return err
}
func (d *memDB) DeletePair(ctx context.Context, id uuid.UUID) error {
	var err error
	d.withRead(func(q *memQuerier) { err = q.DeletePair(ctx, id) })
	return err
}
func (d *memDB) DeletePairRequestByID(ctx context.Context, id uuid.UUID) error {
	var err error
	d.withRead(func(q *memQuerier) { err = q.DeletePairRequestByID(ctx, id) })
	return err
}
func (d *memDB) DeletePairRequestsByUser(ctx context.Context, uid uuid.UUID) ([]sqlcgen.PairRequest, error) {
	var res []sqlcgen.PairRequest
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.DeletePairRequestsByUser(ctx, uid) })
	return res, err
}
func (d *memDB) DeleteReaction(ctx context.Context, arg sqlcgen.DeleteReactionParams) (int64, error) {
	var res int64
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.DeleteReaction(ctx, arg) })
	return res, err
}
func (d *memDB) DeleteUser(ctx context.Context, id uuid.UUID) error {
	var err error
	d.withRead(func(q *memQuerier) { err = q.DeleteUser(ctx, id) })
	return err
}
func (d *memDB) GetActivePairRequestByUser(ctx context.Context, uid uuid.UUID) (sqlcgen.PairRequest, error) {
	var res sqlcgen.PairRequest
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.GetActivePairRequestByUser(ctx, uid) })
	return res, err
}
func (d *memDB) GetMomentByID(ctx context.Context, id uuid.UUID) (sqlcgen.Moment, error) {
	var res sqlcgen.Moment
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.GetMomentByID(ctx, id) })
	return res, err
}
func (d *memDB) GetMomentByPairAndSender(ctx context.Context, arg sqlcgen.GetMomentByPairAndSenderParams) (sqlcgen.Moment, error) {
	var res sqlcgen.Moment
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.GetMomentByPairAndSender(ctx, arg) })
	return res, err
}
func (d *memDB) GetMoodByUser(ctx context.Context, uid uuid.UUID) (sqlcgen.Mood, error) {
	var res sqlcgen.Mood
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.GetMoodByUser(ctx, uid) })
	return res, err
}
func (d *memDB) GetPairByID(ctx context.Context, id uuid.UUID) (sqlcgen.Pair, error) {
	var res sqlcgen.Pair
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.GetPairByID(ctx, id) })
	return res, err
}
func (d *memDB) GetPairRequestByID(ctx context.Context, id uuid.UUID) (sqlcgen.PairRequest, error) {
	var res sqlcgen.PairRequest
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.GetPairRequestByID(ctx, id) })
	return res, err
}
func (d *memDB) GetReactionByMoment(ctx context.Context, mid uuid.UUID) (sqlcgen.Reaction, error) {
	var res sqlcgen.Reaction
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.GetReactionByMoment(ctx, mid) })
	return res, err
}
func (d *memDB) GetUserByID(ctx context.Context, id uuid.UUID) (sqlcgen.User, error) {
	var res sqlcgen.User
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.GetUserByID(ctx, id) })
	return res, err
}
func (d *memDB) GetUserByInviteCode(ctx context.Context, code pgtype.Text) (sqlcgen.User, error) {
	var res sqlcgen.User
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.GetUserByInviteCode(ctx, code) })
	return res, err
}
func (d *memDB) GetUserByTokenHash(ctx context.Context, hash []byte) (sqlcgen.User, error) {
	var res sqlcgen.User
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.GetUserByTokenHash(ctx, hash) })
	return res, err
}
func (d *memDB) HasActivePairRequestForCode(ctx context.Context, code string) (bool, error) {
	var res bool
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.HasActivePairRequestForCode(ctx, code) })
	return res, err
}
func (d *memDB) HasActivePairRequestForUser(ctx context.Context, uid uuid.UUID) (bool, error) {
	var res bool
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.HasActivePairRequestForUser(ctx, uid) })
	return res, err
}
func (d *memDB) ListAllMediaKeys(ctx context.Context) ([]string, error) {
	var res []string
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.ListAllMediaKeys(ctx) })
	return res, err
}
func (d *memDB) ListMomentsByPair(ctx context.Context, pid uuid.UUID) ([]sqlcgen.Moment, error) {
	var res []sqlcgen.Moment
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.ListMomentsByPair(ctx, pid) })
	return res, err
}
func (d *memDB) ListMoodsByUsers(ctx context.Context, ids []uuid.UUID) ([]sqlcgen.Mood, error) {
	var res []sqlcgen.Mood
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.ListMoodsByUsers(ctx, ids) })
	return res, err
}
func (d *memDB) ListReactionsByPair(ctx context.Context, pid uuid.UUID) ([]sqlcgen.Reaction, error) {
	var res []sqlcgen.Reaction
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.ListReactionsByPair(ctx, pid) })
	return res, err
}
func (d *memDB) LockActivePairRequestByIDForOwner(ctx context.Context, arg sqlcgen.LockActivePairRequestByIDForOwnerParams) (sqlcgen.PairRequest, error) {
	var res sqlcgen.PairRequest
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.LockActivePairRequestByIDForOwner(ctx, arg) })
	return res, err
}
func (d *memDB) LockActivePairRequestByIDForRequester(ctx context.Context, arg sqlcgen.LockActivePairRequestByIDForRequesterParams) (sqlcgen.PairRequest, error) {
	var res sqlcgen.PairRequest
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.LockActivePairRequestByIDForRequester(ctx, arg) })
	return res, err
}
func (d *memDB) LockPairByID(ctx context.Context, id uuid.UUID) (sqlcgen.Pair, error) {
	var res sqlcgen.Pair
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.LockPairByID(ctx, id) })
	return res, err
}
func (d *memDB) LockUserByID(ctx context.Context, id uuid.UUID) (sqlcgen.User, error) {
	var res sqlcgen.User
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.LockUserByID(ctx, id) })
	return res, err
}
func (d *memDB) LockUsersByIDs(ctx context.Context, ids []uuid.UUID) ([]sqlcgen.User, error) {
	var res []sqlcgen.User
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.LockUsersByIDs(ctx, ids) })
	return res, err
}
func (d *memDB) MarkReactionNotified(ctx context.Context, arg sqlcgen.MarkReactionNotifiedParams) (int64, error) {
	var res int64
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.MarkReactionNotified(ctx, arg) })
	return res, err
}
func (d *memDB) SetUserPaired(ctx context.Context, arg sqlcgen.SetUserPairedParams) error {
	var err error
	d.withRead(func(q *memQuerier) { err = q.SetUserPaired(ctx, arg) })
	return err
}
func (d *memDB) SetUserUnpaired(ctx context.Context, arg sqlcgen.SetUserUnpairedParams) error {
	var err error
	d.withRead(func(q *memQuerier) { err = q.SetUserUnpaired(ctx, arg) })
	return err
}
func (d *memDB) TouchUserLastSeen(ctx context.Context, id uuid.UUID) error {
	var err error
	d.withRead(func(q *memQuerier) { err = q.TouchUserLastSeen(ctx, id) })
	return err
}
func (d *memDB) UpdatePairStartedOn(ctx context.Context, arg sqlcgen.UpdatePairStartedOnParams) (sqlcgen.Pair, error) {
	var res sqlcgen.Pair
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.UpdatePairStartedOn(ctx, arg) })
	return res, err
}
func (d *memDB) UpdateUserAvatar(ctx context.Context, arg sqlcgen.UpdateUserAvatarParams) (sqlcgen.User, error) {
	var res sqlcgen.User
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.UpdateUserAvatar(ctx, arg) })
	return res, err
}
func (d *memDB) UpdateUserInviteCode(ctx context.Context, arg sqlcgen.UpdateUserInviteCodeParams) (sqlcgen.User, error) {
	var res sqlcgen.User
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.UpdateUserInviteCode(ctx, arg) })
	return res, err
}
func (d *memDB) UpdateUserProfile(ctx context.Context, arg sqlcgen.UpdateUserProfileParams) (sqlcgen.User, error) {
	var res sqlcgen.User
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.UpdateUserProfile(ctx, arg) })
	return res, err
}
func (d *memDB) UpdateUserPushToken(ctx context.Context, arg sqlcgen.UpdateUserPushTokenParams) error {
	var err error
	d.withRead(func(q *memQuerier) { err = q.UpdateUserPushToken(ctx, arg) })
	return err
}
func (d *memDB) UpsertMood(ctx context.Context, arg sqlcgen.UpsertMoodParams) (sqlcgen.Mood, error) {
	var res sqlcgen.Mood
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.UpsertMood(ctx, arg) })
	return res, err
}
func (d *memDB) UpsertReaction(ctx context.Context, arg sqlcgen.UpsertReactionParams) (sqlcgen.Reaction, error) {
	var res sqlcgen.Reaction
	var err error
	d.withRead(func(q *memQuerier) { res, err = q.UpsertReaction(ctx, arg) })
	return res, err
}

// --- memQuerier implementations ---

func (q *memQuerier) CreateUser(_ context.Context, arg sqlcgen.CreateUserParams) (sqlcgen.User, error) {
	for _, u := range q.st.users {
		if arg.InviteCode.Valid && u.InviteCode.Valid && u.InviteCode.String == arg.InviteCode.String {
			return sqlcgen.User{}, &pgconn.PgError{Code: "23505"}
		}
	}
	now := time.Now().UTC()
	u := sqlcgen.User{
		ID:         arg.ID,
		Name:       arg.Name,
		TokenHash:  append([]byte(nil), arg.TokenHash...),
		InviteCode: arg.InviteCode,
		Platform:   arg.Platform,
		PushToken:  arg.PushToken,
		Timezone:   arg.Timezone,
		CreatedAt:  now,
		LastSeenAt: now,
	}
	q.st.users[u.ID] = u
	return u, nil
}

func (q *memQuerier) GetUserByID(_ context.Context, id uuid.UUID) (sqlcgen.User, error) {
	u, ok := q.st.users[id]
	if !ok {
		return sqlcgen.User{}, pgx.ErrNoRows
	}
	return u, nil
}

func (q *memQuerier) GetUserByTokenHash(_ context.Context, hash []byte) (sqlcgen.User, error) {
	for _, u := range q.st.users {
		if bytes.Equal(u.TokenHash, hash) {
			return u, nil
		}
	}
	return sqlcgen.User{}, pgx.ErrNoRows
}

func (q *memQuerier) GetUserByInviteCode(_ context.Context, code pgtype.Text) (sqlcgen.User, error) {
	if !code.Valid {
		return sqlcgen.User{}, pgx.ErrNoRows
	}
	for _, u := range q.st.users {
		if u.InviteCode.Valid && u.InviteCode.String == code.String {
			return u, nil
		}
	}
	return sqlcgen.User{}, pgx.ErrNoRows
}

func (q *memQuerier) LockUserByID(ctx context.Context, id uuid.UUID) (sqlcgen.User, error) {
	return q.GetUserByID(ctx, id)
}

func (q *memQuerier) LockUsersByIDs(_ context.Context, ids []uuid.UUID) ([]sqlcgen.User, error) {
	var out []sqlcgen.User
	for _, id := range ids {
		if u, ok := q.st.users[id]; ok {
			out = append(out, u)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID.String() < out[j].ID.String() })
	return out, nil
}

func (q *memQuerier) UpdateUserProfile(_ context.Context, arg sqlcgen.UpdateUserProfileParams) (sqlcgen.User, error) {
	u, ok := q.st.users[arg.ID]
	if !ok {
		return sqlcgen.User{}, pgx.ErrNoRows
	}
	u.Name = arg.Name
	u.Timezone = arg.Timezone
	q.st.users[arg.ID] = u
	return u, nil
}

func (q *memQuerier) UpdateUserAvatar(_ context.Context, arg sqlcgen.UpdateUserAvatarParams) (sqlcgen.User, error) {
	u, ok := q.st.users[arg.ID]
	if !ok {
		return sqlcgen.User{}, pgx.ErrNoRows
	}
	u.AvatarKey = arg.AvatarKey
	q.st.users[arg.ID] = u
	return u, nil
}

func (q *memQuerier) UpdateUserPushToken(_ context.Context, arg sqlcgen.UpdateUserPushTokenParams) error {
	u, ok := q.st.users[arg.ID]
	if !ok {
		return nil
	}
	u.PushToken = arg.PushToken
	u.Platform = arg.Platform
	q.st.users[arg.ID] = u
	return nil
}

func (q *memQuerier) ClearUserPushToken(_ context.Context, arg sqlcgen.ClearUserPushTokenParams) error {
	u, ok := q.st.users[arg.ID]
	if !ok {
		return nil
	}
	if u.PushToken.Valid && arg.PushToken.Valid && u.PushToken.String == arg.PushToken.String {
		u.PushToken = pgtype.Text{}
		q.st.users[arg.ID] = u
	}
	return nil
}

func (q *memQuerier) UpdateUserInviteCode(_ context.Context, arg sqlcgen.UpdateUserInviteCodeParams) (sqlcgen.User, error) {
	for id, u := range q.st.users {
		if id != arg.ID && arg.InviteCode.Valid && u.InviteCode.Valid && u.InviteCode.String == arg.InviteCode.String {
			return sqlcgen.User{}, &pgconn.PgError{Code: "23505"}
		}
	}
	u, ok := q.st.users[arg.ID]
	if !ok {
		return sqlcgen.User{}, pgx.ErrNoRows
	}
	u.InviteCode = arg.InviteCode
	q.st.users[arg.ID] = u
	return u, nil
}

func (q *memQuerier) SetUserPaired(_ context.Context, arg sqlcgen.SetUserPairedParams) error {
	u, ok := q.st.users[arg.ID]
	if !ok {
		return nil
	}
	u.PairID = arg.PairID
	u.InviteCode = pgtype.Text{}
	q.st.users[arg.ID] = u
	return nil
}

func (q *memQuerier) SetUserUnpaired(_ context.Context, arg sqlcgen.SetUserUnpairedParams) error {
	for id, u := range q.st.users {
		if id != arg.ID && arg.InviteCode.Valid && u.InviteCode.Valid && u.InviteCode.String == arg.InviteCode.String {
			return &pgconn.PgError{Code: "23505"}
		}
	}
	u, ok := q.st.users[arg.ID]
	if !ok {
		return nil
	}
	u.PairID = uuid.NullUUID{}
	u.InviteCode = arg.InviteCode
	q.st.users[arg.ID] = u
	return nil
}

func (q *memQuerier) TouchUserLastSeen(_ context.Context, id uuid.UUID) error {
	if u, ok := q.st.users[id]; ok {
		u.LastSeenAt = time.Now().UTC()
		q.st.users[id] = u
	}
	return nil
}

func (q *memQuerier) DeleteUser(_ context.Context, id uuid.UUID) error {
	delete(q.st.users, id)
	delete(q.st.moods, id)
	for rid, r := range q.st.pairRequests {
		if r.RequesterID == id || r.OwnerID == id {
			delete(q.st.pairRequests, rid)
		}
	}
	return nil
}

func (q *memQuerier) DeleteInactiveUnpairedUsers(_ context.Context, cutoff time.Time) ([]sqlcgen.DeleteInactiveUnpairedUsersRow, error) {
	var out []sqlcgen.DeleteInactiveUnpairedUsersRow
	for id, u := range q.st.users {
		if !u.PairID.Valid && u.LastSeenAt.Before(cutoff) {
			out = append(out, sqlcgen.DeleteInactiveUnpairedUsersRow{ID: id, AvatarKey: u.AvatarKey})
			delete(q.st.users, id)
		}
	}
	return out, nil
}

func (q *memQuerier) ListAllMediaKeys(_ context.Context) ([]string, error) {
	set := make(map[string]struct{})
	for _, u := range q.st.users {
		if u.AvatarKey.Valid {
			set[u.AvatarKey.String] = struct{}{}
		}
	}
	for _, m := range q.st.moments {
		if m.ImageKey.Valid {
			set[m.ImageKey.String] = struct{}{}
		}
		if m.ThumbKey.Valid {
			set[m.ThumbKey.String] = struct{}{}
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	return out, nil
}

func (q *memQuerier) CreatePair(_ context.Context, arg sqlcgen.CreatePairParams) (sqlcgen.Pair, error) {
	p := sqlcgen.Pair{
		ID:        arg.ID,
		UserAID:   arg.UserAID,
		UserBID:   arg.UserBID,
		StartedOn: arg.StartedOn,
		CreatedAt: time.Now().UTC(),
	}
	q.st.pairs[p.ID] = p
	return p, nil
}

func (q *memQuerier) GetPairByID(_ context.Context, id uuid.UUID) (sqlcgen.Pair, error) {
	p, ok := q.st.pairs[id]
	if !ok {
		return sqlcgen.Pair{}, pgx.ErrNoRows
	}
	return p, nil
}

func (q *memQuerier) LockPairByID(ctx context.Context, id uuid.UUID) (sqlcgen.Pair, error) {
	return q.GetPairByID(ctx, id)
}

func (q *memQuerier) UpdatePairStartedOn(_ context.Context, arg sqlcgen.UpdatePairStartedOnParams) (sqlcgen.Pair, error) {
	p, ok := q.st.pairs[arg.ID]
	if !ok {
		return sqlcgen.Pair{}, pgx.ErrNoRows
	}
	p.StartedOn = arg.StartedOn
	q.st.pairs[arg.ID] = p
	return p, nil
}

func (q *memQuerier) deleteReactionNotificationsForMoment(momentID uuid.UUID) {
	for k := range q.st.reactionNotifications {
		if k.MomentID == momentID {
			delete(q.st.reactionNotifications, k)
		}
	}
}

func (q *memQuerier) DeletePair(_ context.Context, id uuid.UUID) error {
	delete(q.st.pairs, id)
	for mid, m := range q.st.moments {
		if m.PairID == id {
			delete(q.st.moments, mid)
			delete(q.st.reactions, mid)
			q.deleteReactionNotificationsForMoment(mid)
		}
	}
	return nil
}

func (q *memQuerier) CreatePairRequest(_ context.Context, arg sqlcgen.CreatePairRequestParams) (sqlcgen.PairRequest, error) {
	for _, r := range q.st.pairRequests {
		if r.RequesterID == arg.RequesterID || r.OwnerID == arg.OwnerID {
			return sqlcgen.PairRequest{}, &pgconn.PgError{Code: "23505"}
		}
	}
	r := sqlcgen.PairRequest{
		ID:          arg.ID,
		RequesterID: arg.RequesterID,
		OwnerID:     arg.OwnerID,
		Code:        arg.Code,
		CreatedAt:   time.Now().UTC(),
		ExpiresAt:   arg.ExpiresAt,
	}
	q.st.pairRequests[r.ID] = r
	return r, nil
}

func (q *memQuerier) GetPairRequestByID(_ context.Context, id uuid.UUID) (sqlcgen.PairRequest, error) {
	r, ok := q.st.pairRequests[id]
	if !ok {
		return sqlcgen.PairRequest{}, pgx.ErrNoRows
	}
	return r, nil
}

func (q *memQuerier) GetActivePairRequestByUser(_ context.Context, uid uuid.UUID) (sqlcgen.PairRequest, error) {
	now := time.Now().UTC()
	for _, r := range q.st.pairRequests {
		if (r.RequesterID == uid || r.OwnerID == uid) && r.ExpiresAt.After(now) {
			return r, nil
		}
	}
	return sqlcgen.PairRequest{}, pgx.ErrNoRows
}

func (q *memQuerier) HasActivePairRequestForUser(_ context.Context, uid uuid.UUID) (bool, error) {
	now := time.Now().UTC()
	for _, r := range q.st.pairRequests {
		if (r.RequesterID == uid || r.OwnerID == uid) && r.ExpiresAt.After(now) {
			return true, nil
		}
	}
	return false, nil
}

func (q *memQuerier) HasActivePairRequestForCode(_ context.Context, code string) (bool, error) {
	now := time.Now().UTC()
	for _, r := range q.st.pairRequests {
		if r.Code == code && r.ExpiresAt.After(now) {
			return true, nil
		}
	}
	return false, nil
}

func (q *memQuerier) LockActivePairRequestByIDForOwner(_ context.Context, arg sqlcgen.LockActivePairRequestByIDForOwnerParams) (sqlcgen.PairRequest, error) {
	r, ok := q.st.pairRequests[arg.ID]
	if !ok || r.OwnerID != arg.OwnerID || !r.ExpiresAt.After(time.Now().UTC()) {
		return sqlcgen.PairRequest{}, pgx.ErrNoRows
	}
	return r, nil
}

func (q *memQuerier) LockActivePairRequestByIDForRequester(_ context.Context, arg sqlcgen.LockActivePairRequestByIDForRequesterParams) (sqlcgen.PairRequest, error) {
	r, ok := q.st.pairRequests[arg.ID]
	if !ok || r.RequesterID != arg.RequesterID || !r.ExpiresAt.After(time.Now().UTC()) {
		return sqlcgen.PairRequest{}, pgx.ErrNoRows
	}
	return r, nil
}

func (q *memQuerier) DeletePairRequestByID(_ context.Context, id uuid.UUID) error {
	delete(q.st.pairRequests, id)
	return nil
}

func (q *memQuerier) DeleteIncomingPairRequestByOwner(_ context.Context, ownerID uuid.UUID) ([]sqlcgen.PairRequest, error) {
	var out []sqlcgen.PairRequest
	for id, r := range q.st.pairRequests {
		if r.OwnerID == ownerID {
			out = append(out, r)
			delete(q.st.pairRequests, id)
		}
	}
	return out, nil
}

func (q *memQuerier) DeletePairRequestsByUser(_ context.Context, uid uuid.UUID) ([]sqlcgen.PairRequest, error) {
	var out []sqlcgen.PairRequest
	for id, r := range q.st.pairRequests {
		if r.RequesterID == uid || r.OwnerID == uid {
			out = append(out, r)
			delete(q.st.pairRequests, id)
		}
	}
	return out, nil
}

func (q *memQuerier) DeleteExpiredPairRequestsForUsers(_ context.Context, ids []uuid.UUID) ([]sqlcgen.PairRequest, error) {
	now := time.Now().UTC()
	idSet := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		idSet[id] = struct{}{}
	}
	var out []sqlcgen.PairRequest
	for id, r := range q.st.pairRequests {
		if !r.ExpiresAt.After(now) {
			_, m1 := idSet[r.RequesterID]
			_, m2 := idSet[r.OwnerID]
			if m1 || m2 {
				out = append(out, r)
				delete(q.st.pairRequests, id)
			}
		}
	}
	return out, nil
}

func (q *memQuerier) DeleteExpiredPairRequests(_ context.Context) ([]sqlcgen.PairRequest, error) {
	now := time.Now().UTC()
	var out []sqlcgen.PairRequest
	for id, r := range q.st.pairRequests {
		if !r.ExpiresAt.After(now) {
			out = append(out, r)
			delete(q.st.pairRequests, id)
		}
	}
	return out, nil
}

func (q *memQuerier) CreateMoment(_ context.Context, arg sqlcgen.CreateMomentParams) (sqlcgen.Moment, error) {
	for _, m := range q.st.moments {
		if m.PairID == arg.PairID && m.SenderID == arg.SenderID {
			return sqlcgen.Moment{}, &pgconn.PgError{Code: "23505"}
		}
	}
	m := sqlcgen.Moment{
		ID:        arg.ID,
		PairID:    arg.PairID,
		SenderID:  arg.SenderID,
		Type:      arg.Type,
		Source:    arg.Source,
		ImageKey:  arg.ImageKey,
		ThumbKey:  arg.ThumbKey,
		Width:     arg.Width,
		Height:    arg.Height,
		Text:      arg.Text,
		BgColor:   arg.BgColor,
		CreatedAt: time.Now().UTC(),
	}
	q.st.moments[m.ID] = m
	return m, nil
}

func (q *memQuerier) GetMomentByID(_ context.Context, id uuid.UUID) (sqlcgen.Moment, error) {
	m, ok := q.st.moments[id]
	if !ok {
		return sqlcgen.Moment{}, pgx.ErrNoRows
	}
	return m, nil
}

func (q *memQuerier) GetMomentByPairAndSender(_ context.Context, arg sqlcgen.GetMomentByPairAndSenderParams) (sqlcgen.Moment, error) {
	for _, m := range q.st.moments {
		if m.PairID == arg.PairID && m.SenderID == arg.SenderID {
			return m, nil
		}
	}
	return sqlcgen.Moment{}, pgx.ErrNoRows
}

func (q *memQuerier) ListMomentsByPair(_ context.Context, pairID uuid.UUID) ([]sqlcgen.Moment, error) {
	var out []sqlcgen.Moment
	for _, m := range q.st.moments {
		if m.PairID == pairID {
			out = append(out, m)
		}
	}
	return out, nil
}

func (q *memQuerier) DeleteMomentByPairAndSender(_ context.Context, arg sqlcgen.DeleteMomentByPairAndSenderParams) ([]sqlcgen.DeleteMomentByPairAndSenderRow, error) {
	var out []sqlcgen.DeleteMomentByPairAndSenderRow
	for id, m := range q.st.moments {
		if m.PairID == arg.PairID && m.SenderID == arg.SenderID {
			out = append(out, sqlcgen.DeleteMomentByPairAndSenderRow{ImageKey: m.ImageKey, ThumbKey: m.ThumbKey})
			delete(q.st.moments, id)
			delete(q.st.reactions, id)
			q.deleteReactionNotificationsForMoment(id)
		}
	}
	return out, nil
}

func (q *memQuerier) MarkReactionNotified(_ context.Context, arg sqlcgen.MarkReactionNotifiedParams) (int64, error) {
	key := reactionNotificationKey{
		MomentID:  arg.MomentID,
		ReactorID: arg.ReactorID,
		Emoji:     arg.Emoji,
	}
	if _, exists := q.st.reactionNotifications[key]; exists {
		return 0, nil
	}
	q.st.reactionNotifications[key] = struct{}{}
	return 1, nil
}

func (q *memQuerier) UpsertReaction(_ context.Context, arg sqlcgen.UpsertReactionParams) (sqlcgen.Reaction, error) {
	r := sqlcgen.Reaction{
		MomentID:  arg.MomentID,
		ReactorID: arg.ReactorID,
		Emoji:     arg.Emoji,
		CreatedAt: time.Now().UTC(),
	}
	q.st.reactions[arg.MomentID] = r
	return r, nil
}

func (q *memQuerier) GetReactionByMoment(_ context.Context, mid uuid.UUID) (sqlcgen.Reaction, error) {
	r, ok := q.st.reactions[mid]
	if !ok {
		return sqlcgen.Reaction{}, pgx.ErrNoRows
	}
	return r, nil
}

func (q *memQuerier) ListReactionsByPair(_ context.Context, pid uuid.UUID) ([]sqlcgen.Reaction, error) {
	var out []sqlcgen.Reaction
	for mid, r := range q.st.reactions {
		if m, ok := q.st.moments[mid]; ok && m.PairID == pid {
			out = append(out, r)
		}
	}
	return out, nil
}

func (q *memQuerier) DeleteReaction(_ context.Context, arg sqlcgen.DeleteReactionParams) (int64, error) {
	if r, ok := q.st.reactions[arg.MomentID]; ok && r.ReactorID == arg.ReactorID {
		delete(q.st.reactions, arg.MomentID)
		return 1, nil
	}
	return 0, nil
}

func (q *memQuerier) GetMoodByUser(_ context.Context, uid uuid.UUID) (sqlcgen.Mood, error) {
	m, ok := q.st.moods[uid]
	if !ok {
		return sqlcgen.Mood{}, pgx.ErrNoRows
	}
	return m, nil
}

func (q *memQuerier) ListMoodsByUsers(_ context.Context, ids []uuid.UUID) ([]sqlcgen.Mood, error) {
	var out []sqlcgen.Mood
	for _, id := range ids {
		if m, ok := q.st.moods[id]; ok {
			out = append(out, m)
		}
	}
	return out, nil
}

func (q *memQuerier) UpsertMood(_ context.Context, arg sqlcgen.UpsertMoodParams) (sqlcgen.Mood, error) {
	m := sqlcgen.Mood{
		UserID:    arg.UserID,
		Emoji:     arg.Emoji,
		Text:      arg.Text,
		UpdatedAt: time.Now().UTC(),
	}
	q.st.moods[arg.UserID] = m
	return m, nil
}

func (q *memQuerier) DeleteMood(_ context.Context, uid uuid.UUID) error {
	delete(q.st.moods, uid)
	return nil
}

func (q *memQuerier) DeleteMoodsByUsers(_ context.Context, ids []uuid.UUID) error {
	for _, id := range ids {
		delete(q.st.moods, id)
	}
	return nil
}

// --- Test spies for WS & Push ---

type wsEventRecord struct {
	UserID uuid.UUID
	Event  realtime.Event
}

type spyHub struct {
	mu     sync.Mutex
	events []wsEventRecord
}

func (h *spyHub) SendToUser(userID uuid.UUID, ev realtime.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, wsEventRecord{UserID: userID, Event: ev})
}

func (h *spyHub) hasEvent(userID uuid.UUID, eventType string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.events {
		if r.UserID == userID && r.Event.Type == eventType {
			return true
		}
	}
	return false
}

type spyPush struct {
	mu   sync.Mutex
	msgs []push.Message
}

func (p *spyPush) Enqueue(msg push.Message) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.msgs = append(p.msgs, msg)
}

func (p *spyPush) hasPush(userID uuid.UUID, eventType string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range p.msgs {
		if m.UserID == userID && m.Data["type"] == eventType {
			return true
		}
	}
	return false
}

func (p *spyPush) countPushes(userID uuid.UUID, eventType string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	count := 0
	for _, m := range p.msgs {
		if m.UserID == userID && m.Data["type"] == eventType {
			count++
		}
	}
	return count
}

func (p *spyPush) lastTag(userID uuid.UUID, eventType string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := len(p.msgs) - 1; i >= 0; i-- {
		m := p.msgs[i]
		if m.UserID == userID && m.Data["type"] == eventType {
			return m.Tag
		}
	}
	return ""
}

// --- Test harness ---

type testEnv struct {
	t       *testing.T
	db      *memDB
	storage *media.LocalStorage
	hub     *spyHub
	push    *spyPush
	pairSvc *service.PairService
	router  http.Handler
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	db := newMemDB()
	storage, err := media.NewLocalStorage(t.TempDir())
	if err != nil {
		t.Fatalf("storage: %v", err)
	}
	signer := media.NewSigner("http://test.local", "0123456789abcdef0123456789abcdef", 7*24*time.Hour)
	hub := &spyHub{}
	pushSpy := &spyPush{}

	userSvc := service.NewUserService(log, db, storage, signer, hub, pushSpy)
	pairSvc := service.NewPairService(log, db, storage, signer, hub, pushSpy, 24*time.Hour)
	momentSvc := service.NewMomentService(log, db, storage, signer, hub, pushSpy)
	moodSvc := service.NewMoodService(log, db, hub, pushSpy)

	router := httpapi.NewRouter(ctx, httpapi.RouterDeps{
		Log:        log,
		TrustProxy: false,
		Auth:       userSvc,
		Users:      handler.NewUserHandler(log, userSvc, signer, 8<<20),
		Pairs:      handler.NewPairHandler(log, pairSvc, signer),
		Moments:    handler.NewMomentHandler(log, momentSvc, signer, 8<<20),
		Moods:      handler.NewMoodHandler(log, moodSvc),
		Media:      handler.NewMediaHandler(log, storage, signer),
		WS:         handler.NewWSHandler(realtime.NewHub(log)),
		Health:     handler.NewHealthHandler(db),
	})

	return &testEnv{
		t:       t,
		db:      db,
		storage: storage,
		hub:     hub,
		push:    pushSpy,
		pairSvc: pairSvc,
		router:  router,
	}
}

func (e *testEnv) doJSON(method, path, token string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			e.t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "127.0.0.1:12345"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec
}

func (e *testEnv) decodeMap(rec *httptest.ResponseRecorder) map[string]any {
	e.t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		e.t.Fatalf("decode json (%s): %v", rec.Body.String(), err)
	}
	return m
}

func (e *testEnv) errorCode(rec *httptest.ResponseRecorder) string {
	m := e.decodeMap(rec)
	errObj, _ := m["error"].(map[string]any)
	code, _ := errObj["code"].(string)
	return code
}

func (e *testEnv) register(name, platform, pushToken string) (token, code string, id uuid.UUID) {
	e.t.Helper()
	rec := e.doJSON(http.MethodPost, "/v1/users", "", map[string]any{
		"name":       name,
		"platform":   platform,
		"timezone":   "Asia/Almaty",
		"push_token": pushToken,
	})
	if rec.Code != http.StatusCreated {
		e.t.Fatalf("register %s failed: %d %s", name, rec.Code, rec.Body.String())
	}
	m := e.decodeMap(rec)
	token = m["token"].(string)
	code = m["invite_code"].(string)
	userObj := m["user"].(map[string]any)
	id = uuid.MustParse(userObj["id"].(string))
	return token, code, id
}

func samplePNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 255, G: 122, B: 154, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func (e *testEnv) uploadMultipart(method, path, token string, fields map[string]string, fileBytes []byte) *httptest.ResponseRecorder {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	if fileBytes != nil {
		fw, _ := mw.CreateFormFile("file", "photo.png")
		_, _ = fw.Write(fileBytes)
	}
	_ = mw.Close()

	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec
}

func TestEndToEndCoupleWorkflow(t *testing.T) {
	env := newTestEnv(t)

	// 1. Healthcheck
	rec := env.doJSON(http.MethodGet, "/v1/healthz", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz expected 200, got %d", rec.Code)
	}

	// 2. Unauthorized check
	rec = env.doJSON(http.MethodGet, "/v1/me", "invalid-token", nil)
	if rec.Code != http.StatusUnauthorized || env.errorCode(rec) != domain.CodeUnauthorized {
		t.Fatalf("expected 401 UNAUTHORIZED, got %d %s", rec.Code, rec.Body.String())
	}

	// 3. Register Alice, Bob, Charlie
	aliceTok, aliceCode, aliceID := env.register("Айгерим", "ios", "fcm-alice")
	bobTok, bobCode, bobID := env.register("Ернар", "android", "fcm-bob")
	charlieTok, _, _ := env.register("Диас", "ios", "fcm-charlie")
	_ = bobCode

	if len(aliceCode) != 9 || aliceCode[4] != '-' {
		t.Fatalf("expected XXXX-XXXX invite code, got %q", aliceCode)
	}

	// 4. Cannot use own code
	rec = env.doJSON(http.MethodPost, "/v1/pair-requests", aliceTok, map[string]any{"code": aliceCode})
	if rec.Code != http.StatusBadRequest || env.errorCode(rec) != domain.CodeInviteCodeOwn {
		t.Fatalf("expected 400 INVITE_CODE_OWN, got %d %s", rec.Code, rec.Body.String())
	}

	// 5. Bob enters Alice's code in lowercase without hyphen -> pending request
	rawLower := strings.ToLower(strings.ReplaceAll(aliceCode, "-", ""))
	rec = env.doJSON(http.MethodPost, "/v1/pair-requests", bobTok, map[string]any{"code": rawLower})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pair request failed: %d %s", rec.Code, rec.Body.String())
	}
	reqID1 := env.decodeMap(rec)["request"].(map[string]any)["id"].(string)

	if !env.hub.hasEvent(aliceID, realtime.EventPairRequestCreated) {
		t.Fatal("Alice should receive WS pair_request.created")
	}
	if !env.push.hasPush(aliceID, realtime.EventPairRequestCreated) {
		t.Fatal("Alice should receive push pair_request.created")
	}

	// 6. Charlie enters Alice's busy code -> 409 CODE_BUSY
	rec = env.doJSON(http.MethodPost, "/v1/pair-requests", charlieTok, map[string]any{"code": aliceCode})
	if rec.Code != http.StatusConflict || env.errorCode(rec) != domain.CodeCodeBusy {
		t.Fatalf("expected 409 CODE_BUSY, got %d %s", rec.Code, rec.Body.String())
	}

	// 7. Bob cancels -> Alice's invite code remains valid!
	rec = env.doJSON(http.MethodDelete, "/v1/pair-requests/"+reqID1, bobTok, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("cancel pair request expected 204, got %d %s", rec.Code, rec.Body.String())
	}
	if !env.hub.hasEvent(aliceID, realtime.EventPairRequestCancelled) {
		t.Fatal("Alice should receive WS pair_request.cancelled")
	}

	// 8. Bob requests again with SAME code, then Alice declines -> code burned & replaced!
	rec = env.doJSON(http.MethodPost, "/v1/pair-requests", bobTok, map[string]any{"code": aliceCode})
	if rec.Code != http.StatusCreated {
		t.Fatalf("second request with same code should succeed after cancel, got %d %s", rec.Code, rec.Body.String())
	}
	reqID2 := env.decodeMap(rec)["request"].(map[string]any)["id"].(string)

	rec = env.doJSON(http.MethodPost, "/v1/pair-requests/"+reqID2+"/decline", aliceTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("decline failed: %d %s", rec.Code, rec.Body.String())
	}
	aliceCode2 := env.decodeMap(rec)["invite_code"].(string)
	if aliceCode2 == aliceCode {
		t.Fatal("declining must issue a new invite code")
	}
	if !env.hub.hasEvent(bobID, realtime.EventPairRequestDeclined) {
		t.Fatal("Bob should receive WS pair_request.declined")
	}

	// Old code must now return 404 INVITE_CODE_NOT_FOUND
	rec = env.doJSON(http.MethodPost, "/v1/pair-requests", bobTok, map[string]any{"code": aliceCode})
	if rec.Code != http.StatusNotFound || env.errorCode(rec) != domain.CodeInviteCodeNotFound {
		t.Fatalf("burned code should return 404, got %d %s", rec.Code, rec.Body.String())
	}

	// 9. Bob requests with Alice's new code, Alice regenerates code -> cancels pending request!
	rec = env.doJSON(http.MethodPost, "/v1/pair-requests", bobTok, map[string]any{"code": aliceCode2})
	if rec.Code != http.StatusCreated {
		t.Fatalf("request with aliceCode2 failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = env.doJSON(http.MethodPost, "/v1/invite-code/regenerate", aliceTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("regenerate failed: %d %s", rec.Code, rec.Body.String())
	}
	aliceCode3 := env.decodeMap(rec)["invite_code"].(string)
	// Verify Bob has no active request now
	rec = env.doJSON(http.MethodGet, "/v1/pair-requests/current", bobTok, nil)
	if env.decodeMap(rec)["request"] != nil {
		t.Fatalf("expected Bob's request cancelled on code regenerate, got %s", rec.Body.String())
	}

	// 10. Bob requests with aliceCode3 -> Alice accepts -> Pair created with started_on = null!
	rec = env.doJSON(http.MethodPost, "/v1/pair-requests", bobTok, map[string]any{"code": aliceCode3})
	if rec.Code != http.StatusCreated {
		t.Fatalf("request with aliceCode3 failed: %d %s", rec.Code, rec.Body.String())
	}
	reqID4 := env.decodeMap(rec)["request"].(map[string]any)["id"].(string)

	rec = env.doJSON(http.MethodPost, "/v1/pair-requests/"+reqID4+"/accept", aliceTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("accept failed: %d %s", rec.Code, rec.Body.String())
	}
	pairResp := env.decodeMap(rec)
	pairObj := pairResp["pair"].(map[string]any)
	if pairObj["started_on"] != nil {
		t.Fatalf("expected started_on to be null initially (streak=0), got %v", pairObj["started_on"])
	}
	if !env.hub.hasEvent(bobID, realtime.EventPairCreated) || !env.push.hasPush(bobID, realtime.EventPairCreated) {
		t.Fatal("Bob should receive WS and push pair.created")
	}

	// 11. Set started_on date and then reset back to null (streak=0)
	rec = env.doJSON(http.MethodPatch, "/v1/pair", bobTok, map[string]any{"started_on": "2024-02-14"})
	if rec.Code != http.StatusOK {
		t.Fatalf("update started_on failed: %d %s", rec.Code, rec.Body.String())
	}
	if env.decodeMap(rec)["pair"].(map[string]any)["started_on"] != "2024-02-14" {
		t.Fatalf("unexpected started_on: %s", rec.Body.String())
	}
	if !env.hub.hasEvent(aliceID, realtime.EventPairUpdated) {
		t.Fatal("Alice should receive WS pair.updated")
	}

	rec = env.doJSON(http.MethodPatch, "/v1/pair", aliceTok, map[string]any{"started_on": nil})
	if rec.Code != http.StatusOK || env.decodeMap(rec)["pair"].(map[string]any)["started_on"] != nil {
		t.Fatalf("expected started_on reset to null, got %d %s", rec.Code, rec.Body.String())
	}

	// 12. Upload photo moment (Alice) + note moment (Bob), test signed media download & replacement
	rec = env.uploadMultipart(http.MethodPost, "/v1/moments", aliceTok, map[string]string{
		"type":   "photo",
		"source": "camera",
	}, samplePNG(800, 600))
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload photo moment failed: %d %s", rec.Code, rec.Body.String())
	}
	photoPush := env.push.msgs[len(env.push.msgs)-1]
	if photoPush.Data["image_url"] != "" || photoPush.Data["thumb_url"] != "" {
		t.Fatalf("photo push leaked signed media URL through FCM/APNs: %+v", photoPush)
	}
	moment1 := env.decodeMap(rec)["moment"].(map[string]any)
	moment1ID := moment1["id"].(string)
	thumbURL1 := moment1["thumb_url"].(string)

	// Signed URL works
	u, _ := url.Parse(thumbURL1)
	mediaRec := env.doJSON(http.MethodGet, u.RequestURI(), "", nil)
	if mediaRec.Code != http.StatusOK || mediaRec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("signed media download failed: %d ct=%s", mediaRec.Code, mediaRec.Header().Get("Content-Type"))
	}
	// Tampered signature rejected
	tamperedRec := env.doJSON(http.MethodGet, u.RequestURI()+"tamper", "", nil)
	if tamperedRec.Code != http.StatusUnauthorized {
		t.Fatalf("tampered media URL should return 401, got %d", tamperedRec.Code)
	}

	// Bob sends a note moment
	rec = env.doJSON(http.MethodPost, "/v1/moments", bobTok, map[string]any{
		"type":     "note",
		"text":     "скучаю по тебе",
		"bg_color": "#FF7A9A",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("note moment failed: %d %s", rec.Code, rec.Body.String())
	}
	notePush := env.push.msgs[len(env.push.msgs)-1]
	if notePush.Data["text"] != "" || strings.Contains(notePush.Body, "скучаю") {
		t.Fatalf("note push leaked private note text through FCM/APNs: %+v", notePush)
	}

	// 13. Reactions: Alice cannot react to her own moment; Bob can react to Alice's moment
	rec = env.doJSON(http.MethodPut, "/v1/moments/"+moment1ID+"/reaction", aliceTok, map[string]any{"emoji": "❤️"})
	if rec.Code != http.StatusNotFound || env.errorCode(rec) != domain.CodeMomentNotFound {
		t.Fatalf("reacting to own moment should fail with 404 MOMENT_NOT_FOUND, got %d %s", rec.Code, rec.Body.String())
	}
	rec = env.doJSON(http.MethodPut, "/v1/moments/"+moment1ID+"/reaction", bobTok, map[string]any{"emoji": "❤️"})
	if rec.Code != http.StatusOK {
		t.Fatalf("reaction failed: %d %s", rec.Code, rec.Body.String())
	}
	if !env.hub.hasEvent(aliceID, realtime.EventReactionUpdated) {
		t.Fatal("Alice should receive WS reaction.updated")
	}

	// 14. Alice sends a SECOND photo -> replaces first moment, deletes old files from disk, cascades old reaction!
	rec = env.uploadMultipart(http.MethodPost, "/v1/moments", aliceTok, map[string]string{
		"type":   "drawing",
	}, samplePNG(400, 400))
	if rec.Code != http.StatusCreated {
		t.Fatalf("second moment failed: %d %s", rec.Code, rec.Body.String())
	}
	// Verify only 2 files exist in storage (full + thumb of moment2, old ones deleted)
	stored, err := env.storage.ListAll(context.Background())
	if err != nil || len(stored) != 2 {
		t.Fatalf("expected exactly 2 stored media files after replace, got %d (%v)", len(stored), err)
	}

	// 15. Mood is separate from moment & appears on widget; push stays privacy-safe
	beforeMoodPushes := len(env.push.msgs)
	rec = env.doJSON(http.MethodPut, "/v1/mood", aliceTok, map[string]any{"emoji": "🥰", "text": "счастлива"})
	if rec.Code != http.StatusOK {
		t.Fatalf("set mood failed: %d %s", rec.Code, rec.Body.String())
	}
	if len(env.push.msgs) <= beforeMoodPushes {
		t.Fatal("expected mood.updated push on SetMood")
	}
	moodPush := env.push.msgs[len(env.push.msgs)-1]
	if moodPush.Data["mood_text"] != "" || strings.Contains(moodPush.Body, "счастлива") {
		t.Fatalf("SetMood push leaked private mood text: %+v", moodPush)
	}

	rec = env.doJSON(http.MethodGet, "/v1/widget", bobTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get widget failed: %d %s", rec.Code, rec.Body.String())
	}
	widgetResp := env.decodeMap(rec)
	if widgetResp["paired"] != true || widgetResp["partner_moment"] == nil {
		t.Fatalf("expected paired widget with partner_moment, got %s", rec.Body.String())
	}
	partnerMood := widgetResp["partner"].(map[string]any)["mood"].(map[string]any)
	if partnerMood["emoji"] != "🥰" {
		t.Fatalf("expected partner mood on widget, got %+v", partnerMood)
	}

	// 15b. Deleting mood clears widget and dispatches a silent WidgetSync push to partner
	beforeDeletePushes := len(env.push.msgs)
	rec = env.doJSON(http.MethodDelete, "/v1/mood", aliceTok, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete mood failed: %d %s", rec.Code, rec.Body.String())
	}
	if len(env.push.msgs) <= beforeDeletePushes {
		t.Fatal("expected silent mood.updated push on mood deletion")
	}
	clearPush := env.push.msgs[len(env.push.msgs)-1]
	if clearPush.UserID != bobID || !clearPush.WidgetSync ||
		clearPush.Data["type"] != realtime.EventMoodUpdated ||
		clearPush.Title != "" || clearPush.Body != "" {
		t.Fatalf("unexpected clear mood push payload: %+v", clearPush)
	}
	rec = env.doJSON(http.MethodGet, "/v1/widget", bobTok, nil)
	widgetResp = env.decodeMap(rec)
	if widgetResp["partner"].(map[string]any)["mood"] != nil {
		t.Fatalf("expected partner mood cleared on widget, got %+v", widgetResp["partner"])
	}

	// 15c. WebSocket rejects ?token= query parameter (requires Authorization: Bearer header)
	wsQueryReq := httptest.NewRequest(http.MethodGet, "/v1/ws?token="+aliceTok, nil)
	wsQueryRec := httptest.NewRecorder()
	env.router.ServeHTTP(wsQueryRec, wsQueryReq)
	if wsQueryRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when WS token passed in query string, got %d", wsQueryRec.Code)
	}

	// 16. Unpair -> wipes moments, moods, files, issues new invite codes to both!
	rec = env.doJSON(http.MethodDelete, "/v1/pair", bobTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("unpair failed: %d %s", rec.Code, rec.Body.String())
	}
	if !env.hub.hasEvent(aliceID, realtime.EventPairEnded) || !env.push.hasPush(aliceID, realtime.EventPairEnded) {
		t.Fatal("Alice should receive WS + push pair.ended")
	}

	stored, _ = env.storage.ListAll(context.Background())
	if len(stored) != 0 {
		t.Fatalf("expected all pair media deleted on unpair, got %d files", len(stored))
	}

	// Widget now shows unpaired
	rec = env.doJSON(http.MethodGet, "/v1/widget", aliceTok, nil)
	if rec.Code != http.StatusOK || env.decodeMap(rec)["paired"] != false {
		t.Fatalf("expected unpaired widget after unpair, got %d %s", rec.Code, rec.Body.String())
	}

	// 17. Re-pair and test DELETE /v1/me while paired (App Store requirement)
	aliceMe := env.decodeMap(env.doJSON(http.MethodGet, "/v1/me", aliceTok, nil))
	aliceNewCode := aliceMe["invite_code"].(string)
	rec = env.doJSON(http.MethodPost, "/v1/pair-requests", bobTok, map[string]any{"code": aliceNewCode})
	reqID5 := env.decodeMap(rec)["request"].(map[string]any)["id"].(string)
	rec = env.doJSON(http.MethodPost, "/v1/pair-requests/"+reqID5+"/accept", aliceTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("re-pair accept failed: %d", rec.Code)
	}

	// Upload avatar for Bob before deleting Bob's account
	rec = env.uploadMultipart(http.MethodPut, "/v1/me/avatar", bobTok, nil, samplePNG(300, 300))
	if rec.Code != http.StatusOK {
		t.Fatalf("upload avatar failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = env.doJSON(http.MethodDelete, "/v1/me", bobTok, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete account failed: %d %s", rec.Code, rec.Body.String())
	}
	// Bob token is now invalid
	rec = env.doJSON(http.MethodGet, "/v1/me", bobTok, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("deleted user token should be unauthorized, got %d", rec.Code)
	}
	// Alice is unpaired with a fresh invite code and Bob's avatar file was cleaned up
	aliceMeAfter := env.decodeMap(env.doJSON(http.MethodGet, "/v1/me", aliceTok, nil))
	if aliceMeAfter["state"] != string(service.UserStateUnpaired) || aliceMeAfter["invite_code"] == nil {
		t.Fatalf("expected Alice unpaired with fresh invite code, got %+v", aliceMeAfter)
	}
	stored, _ = env.storage.ListAll(context.Background())
	if len(stored) != 0 {
		t.Fatalf("expected Bob's avatar deleted on account deletion, got %d files", len(stored))
	}
}

func TestPairRequestExpirationFreesInviteCode(t *testing.T) {
	env := newTestEnv(t)
	_, aliceCode, aliceID := env.register("Айгерим", "ios", "fcm-a")
	bobTok, _, bobID := env.register("Ернар", "android", "fcm-b")

	rec := env.doJSON(http.MethodPost, "/v1/pair-requests", bobTok, map[string]any{"code": aliceCode})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create request failed: %d", rec.Code)
	}

	// Simulate 24h passing.
	env.db.mu.Lock()
	for id, r := range env.db.state.pairRequests {
		r.ExpiresAt = time.Now().UTC().Add(-time.Minute)
		env.db.state.pairRequests[id] = r
	}
	env.db.mu.Unlock()

	n, err := env.pairSvc.ExpirePairRequests(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("expected 1 expired request, got %d, err=%v", n, err)
	}
	if !env.hub.hasEvent(aliceID, realtime.EventPairRequestExpired) || !env.hub.hasEvent(bobID, realtime.EventPairRequestExpired) {
		t.Fatal("both users should receive WS pair_request.expired")
	}
	if !env.push.hasPush(bobID, realtime.EventPairRequestExpired) {
		t.Fatal("requester should receive push pair_request.expired")
	}

	// Invite code must still be usable after expiration.
	rec = env.doJSON(http.MethodPost, "/v1/pair-requests", bobTok, map[string]any{"code": aliceCode})
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected invite code reusable after expiry, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestPairRequestRateLimit(t *testing.T) {
	env := newTestEnv(t)
	bobTok, _, _ := env.register("Ернар", "ios", "")

	// 10 attempts per minute allowed; 11th must return 429 RATE_LIMITED.
	for i := 0; i < 10; i++ {
		rec := env.doJSON(http.MethodPost, "/v1/pair-requests", bobTok, map[string]any{"code": "K7QM-4XPA"})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("attempt %d: expected 404, got %d", i+1, rec.Code)
		}
	}
	rec := env.doJSON(http.MethodPost, "/v1/pair-requests", bobTok, map[string]any{"code": "K7QM-4XPA"})
	if rec.Code != http.StatusTooManyRequests || env.errorCode(rec) != domain.CodeRateLimited {
		t.Fatalf("11th attempt: expected 429 RATE_LIMITED, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestPrivacyPolicyEndpoints(t *testing.T) {
	env := newTestEnv(t)

	cases := []struct {
		name           string
		path           string
		acceptLanguage string
		wantContains   []string
	}{
		{
			name:         "default ru on /privacy",
			path:         "/privacy",
			wantContains: []string{`lang="ru"`, "Политика конфиденциальности", "AES-256-GCM", "support@maven.org.kz"},
		},
		{
			name:         "english via query param on /privacy-policy",
			path:         "/privacy-policy?lang=en",
			wantContains: []string{`lang="en"`, "Privacy Policy", "Delete Account", "EXIF"},
		},
		{
			name:         "kazakh via query param on /v1/privacy",
			path:         "/v1/privacy?lang=kk",
			wantContains: []string{`lang="kk"`, "Құпиялылық саясаты", "AES-256-GCM"},
		},
		{
			name:           "english via Accept-Language header",
			path:           "/privacy",
			acceptLanguage: "en-US,en;q=0.9",
			wantContains:   []string{`lang="en"`, "Privacy Policy"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.RemoteAddr = "127.0.0.1:12345"
			if tc.acceptLanguage != "" {
				req.Header.Set("Accept-Language", tc.acceptLanguage)
			}
			rec := httptest.NewRecorder()
			env.router.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d", rec.Code)
			}
			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
				t.Fatalf("expected text/html content type, got %q", ct)
			}
			body := rec.Body.String()
			for _, sub := range tc.wantContains {
				if !strings.Contains(body, sub) {
					t.Errorf("response body missing %q", sub)
				}
			}
		})
	}
}

func TestReactionNotificationDeduplicatedPerEmoji(t *testing.T) {
	env := newTestEnv(t)
	aliceTok, aliceCode, aliceID := env.register("Айгерим", "ios", "fcm-alice")
	bobTok, _, _ := env.register("Ернар", "android", "fcm-bob")

	rec := env.doJSON(http.MethodPost, "/v1/pair-requests", bobTok, map[string]any{"code": aliceCode})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create request failed: %d %s", rec.Code, rec.Body.String())
	}
	reqID := env.decodeMap(rec)["request"].(map[string]any)["id"].(string)

	rec = env.doJSON(http.MethodPost, "/v1/pair-requests/"+reqID+"/accept", aliceTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("accept failed: %d %s", rec.Code, rec.Body.String())
	}

	// Alice posts moment 1.
	rec = env.doJSON(http.MethodPost, "/v1/moments", aliceTok, map[string]any{
		"type":     "note",
		"text":     "Привет!",
		"bg_color": "#FF5E8A",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create moment 1 failed: %d %s", rec.Code, rec.Body.String())
	}
	moment1ID := env.decodeMap(rec)["moment"].(map[string]any)["id"].(string)

	// 1. Bob reacts with 😮 -> sends 1st reaction push.
	rec = env.doJSON(http.MethodPut, "/v1/moments/"+moment1ID+"/reaction", bobTok, map[string]any{"emoji": "😮"})
	if rec.Code != http.StatusOK {
		t.Fatalf("react 😮 failed: %d %s", rec.Code, rec.Body.String())
	}
	if got := env.push.countPushes(aliceID, realtime.EventReactionUpdated); got != 1 {
		t.Fatalf("expected 1 reaction push after first 😮, got %d", got)
	}
	if lastTag := env.push.lastTag(aliceID, realtime.EventReactionUpdated); lastTag != "reaction:"+moment1ID {
		t.Fatalf("expected reaction push tag %q, got %q", "reaction:"+moment1ID, lastTag)
	}

	// 2. Bob removes 😮 and sets 😮 again on the same moment -> must NOT send a 2nd push.
	rec = env.doJSON(http.MethodDelete, "/v1/moments/"+moment1ID+"/reaction", bobTok, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete reaction failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = env.doJSON(http.MethodPut, "/v1/moments/"+moment1ID+"/reaction", bobTok, map[string]any{"emoji": "😮"})
	if rec.Code != http.StatusOK {
		t.Fatalf("re-react 😮 failed: %d %s", rec.Code, rec.Body.String())
	}
	if got := env.push.countPushes(aliceID, realtime.EventReactionUpdated); got != 1 {
		t.Fatalf("expected still 1 reaction push after toggling same emoji 😮, got %d", got)
	}

	// 3. Bob reacts with a different emoji ❤️ on moment 1 -> sends 2nd push.
	rec = env.doJSON(http.MethodPut, "/v1/moments/"+moment1ID+"/reaction", bobTok, map[string]any{"emoji": "❤️"})
	if rec.Code != http.StatusOK {
		t.Fatalf("react ❤️ failed: %d %s", rec.Code, rec.Body.String())
	}
	if got := env.push.countPushes(aliceID, realtime.EventReactionUpdated); got != 2 {
		t.Fatalf("expected 2 reaction pushes after new emoji ❤️, got %d", got)
	}

	// 4. Switching back to already-notified 😮 on moment 1 -> must NOT send a 3rd push.
	rec = env.doJSON(http.MethodPut, "/v1/moments/"+moment1ID+"/reaction", bobTok, map[string]any{"emoji": "😮"})
	if rec.Code != http.StatusOK {
		t.Fatalf("switch back to 😮 failed: %d %s", rec.Code, rec.Body.String())
	}
	if got := env.push.countPushes(aliceID, realtime.EventReactionUpdated); got != 2 {
		t.Fatalf("expected still 2 reaction pushes when returning to 😮, got %d", got)
	}

	// 5. Alice posts a brand-new moment 2 -> reacting 😮 sends a fresh push!
	rec = env.doJSON(http.MethodPost, "/v1/moments", aliceTok, map[string]any{
		"type":     "note",
		"text":     "Новый момент!",
		"bg_color": "#7B61FF",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create moment 2 failed: %d %s", rec.Code, rec.Body.String())
	}
	moment2ID := env.decodeMap(rec)["moment"].(map[string]any)["id"].(string)

	rec = env.doJSON(http.MethodPut, "/v1/moments/"+moment2ID+"/reaction", bobTok, map[string]any{"emoji": "😮"})
	if rec.Code != http.StatusOK {
		t.Fatalf("react 😮 on moment 2 failed: %d %s", rec.Code, rec.Body.String())
	}
	if got := env.push.countPushes(aliceID, realtime.EventReactionUpdated); got != 3 {
		t.Fatalf("expected 3 reaction pushes for 😮 on new moment 2, got %d", got)
	}
}

