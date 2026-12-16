package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/theYernar/nuri-backend/internal/media"
	"github.com/theYernar/nuri-backend/internal/repository"
	"github.com/theYernar/nuri-backend/internal/service"
)

const orphanGracePeriod = time.Hour

type Runner struct {
	log              *slog.Logger
	db               repository.DB
	storage          media.Storage
	pairSvc          *service.PairService
	inactiveUserDays int
	wg               sync.WaitGroup
}

func NewRunner(
	log *slog.Logger,
	db repository.DB,
	storage media.Storage,
	pairSvc *service.PairService,
	inactiveUserDays int,
) *Runner {
	if inactiveUserDays <= 0 {
		inactiveUserDays = 90
	}
	return &Runner{
		log:              log,
		db:               db,
		storage:          storage,
		pairSvc:          pairSvc,
		inactiveUserDays: inactiveUserDays,
	}
}

func (r *Runner) Start(ctx context.Context) {
	r.startLoop(ctx, "expire_pair_requests", time.Minute, r.runExpirePairRequests)
	r.startLoop(ctx, "cleanup_orphan_media", 24*time.Hour, r.runCleanupOrphanMedia)
	r.startLoop(ctx, "cleanup_inactive_users", 24*time.Hour, r.runCleanupInactiveUsers)
}

func (r *Runner) Wait() {
	r.wg.Wait()
}

func (r *Runner) startLoop(ctx context.Context, name string, interval time.Duration, fn func(context.Context)) {
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
				r.safeRun(runCtx, name, fn)
				cancel()
			}
		}
	}()
}

func (r *Runner) safeRun(ctx context.Context, name string, fn func(context.Context)) {
	defer func() {
		if rec := recover(); rec != nil {
			r.log.Error("background job panic", "job", name, "panic", rec)
		}
	}()
	fn(ctx)
}

func (r *Runner) runExpirePairRequests(ctx context.Context) {
	n, err := r.pairSvc.ExpirePairRequests(ctx)
	if err != nil {
		r.log.Error("expire pair requests job failed", "err", err)
		return
	}
	if n > 0 {
		r.log.Info("expired pair requests cleaned up", "count", n)
	}
}

func (r *Runner) runCleanupOrphanMedia(ctx context.Context) {
	files, err := r.storage.ListAll(ctx)
	if err != nil {
		r.log.Error("orphan media cleanup: list storage failed", "err", err)
		return
	}
	if len(files) == 0 {
		return
	}

	referenced, err := r.db.ListAllMediaKeys(ctx)
	if err != nil {
		r.log.Error("orphan media cleanup: list db keys failed", "err", err)
		return
	}
	refSet := make(map[string]struct{}, len(referenced))
	for _, k := range referenced {
		refSet[k] = struct{}{}
	}

	cutoff := time.Now().Add(-orphanGracePeriod)
	var toDelete []string
	for _, f := range files {
		if _, ok := refSet[f.Key]; ok {
			continue
		}
		if f.ModTime.After(cutoff) {
			continue
		}
		toDelete = append(toDelete, f.Key)
	}

	if len(toDelete) == 0 {
		return
	}
	if err := r.storage.Delete(ctx, toDelete...); err != nil {
		r.log.Warn("orphan media cleanup: delete errors", "count", len(toDelete), "err", err)
	} else {
		r.log.Info("orphan media cleaned up", "count", len(toDelete))
	}
}

func (r *Runner) runCleanupInactiveUsers(ctx context.Context) {
	cutoff := time.Now().UTC().AddDate(0, 0, -r.inactiveUserDays)
	deleted, err := r.db.DeleteInactiveUnpairedUsers(ctx, cutoff)
	if err != nil {
		r.log.Error("inactive users cleanup failed", "err", err)
		return
	}
	if len(deleted) == 0 {
		return
	}

	var avatarKeys []string
	for _, u := range deleted {
		if u.AvatarKey.Valid {
			avatarKeys = append(avatarKeys, u.AvatarKey.String)
		}
	}
	if len(avatarKeys) > 0 {
		if err := r.storage.Delete(ctx, avatarKeys...); err != nil {
			r.log.Warn("inactive users cleanup: delete avatars failed", "err", err)
		}
	}
	r.log.Info("inactive unpaired users cleaned up", "count", len(deleted))
}
