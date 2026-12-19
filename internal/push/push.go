package push

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/theYernar/nuri-backend/internal/domain"
)

var ErrInvalidToken = errors.New("push token is invalid or unregistered")

type Message struct {
	UserID     uuid.UUID
	Platform   domain.Platform
	Token      string
	Title      string
	Body       string
	Data       map[string]string
	WidgetSync bool
	Tag        string
}

type Provider interface {
	Send(ctx context.Context, msg Message) error
}

type Dispatcher interface {
	Enqueue(msg Message)
}

type InvalidTokenHandler func(ctx context.Context, userID uuid.UUID, token string)

type Queue struct {
	log            *slog.Logger
	provider       Provider
	onInvalidToken InvalidTokenHandler
	ch             chan Message
	workers        int
	wg             sync.WaitGroup
	stopOnce       sync.Once
	cancel         context.CancelFunc
}

func NewQueue(log *slog.Logger, provider Provider, workers, bufferSize int, onInvalidToken InvalidTokenHandler) *Queue {
	if workers <= 0 {
		workers = 4
	}
	if bufferSize <= 0 {
		bufferSize = 512
	}
	return &Queue{
		log:            log,
		provider:       provider,
		onInvalidToken: onInvalidToken,
		ch:             make(chan Message, bufferSize),
		workers:        workers,
	}
}

func (q *Queue) Start(parentCtx context.Context) {
	ctx, cancel := context.WithCancel(parentCtx)
	q.cancel = cancel
	for i := 0; i < q.workers; i++ {
		q.wg.Add(1)
		go q.worker(ctx)
	}
}

func (q *Queue) Stop() {
	q.stopOnce.Do(func() {
		close(q.ch)
		q.wg.Wait()
		if q.cancel != nil {
			q.cancel()
		}
	})
}

func (q *Queue) Enqueue(msg Message) {
	if msg.Token == "" {
		return
	}
	select {
	case q.ch <- msg:
	default:
		q.log.Warn("push queue full, dropping message", "user_id", msg.UserID, "type", msg.Data["type"])
	}
}

func (q *Queue) worker(ctx context.Context) {
	defer q.wg.Done()
	for msg := range q.ch {
		q.sendWithRetry(ctx, msg)
	}
}

func (q *Queue) sendWithRetry(ctx context.Context, msg Message) {
	backoffs := []time.Duration{0, 500 * time.Millisecond, 2 * time.Second}
	var lastErr error
	for attempt, delay := range backoffs {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}
		sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := q.provider.Send(sendCtx, msg)
		cancel()
		if err == nil {
			return
		}
		if errors.Is(err, ErrInvalidToken) {
			q.log.Info("clearing invalid push token", "user_id", msg.UserID)
			if q.onInvalidToken != nil {
				cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 5*time.Second)
				q.onInvalidToken(cleanCtx, msg.UserID, msg.Token)
				cleanCancel()
			}
			return
		}
		lastErr = err
		q.log.Warn("push attempt failed", "attempt", attempt+1, "user_id", msg.UserID, "err", err)
	}
	q.log.Error("push delivery exhausted retries", "user_id", msg.UserID, "type", msg.Data["type"], "err", lastErr)
}

type NoopProvider struct {
	log *slog.Logger
}

func NewNoopProvider(log *slog.Logger) *NoopProvider {
	return &NoopProvider{log: log}
}

func (n *NoopProvider) Send(_ context.Context, msg Message) error {
	n.log.Info("push skipped (FCM not configured)",
		"user_id", msg.UserID,
		"platform", msg.Platform,
		"title", msg.Title,
		"body", msg.Body,
		"widget_sync", msg.WidgetSync,
		"data", msg.Data,
	)
	return nil
}
