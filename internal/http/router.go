package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"github.com/theYernar/nuri-backend/internal/http/handler"
	"github.com/theYernar/nuri-backend/internal/http/middleware"
)

type RouterDeps struct {
	Log        *slog.Logger
	TrustProxy bool
	Auth       middleware.UserAuthenticator
	Users      *handler.UserHandler
	Pairs      *handler.PairHandler
	Moments    *handler.MomentHandler
	Moods      *handler.MoodHandler
	Media      *handler.MediaHandler
	WS         *handler.WSHandler
	Health     *handler.HealthHandler
	Legal      *handler.LegalHandler
}

func NewRouter(ctx context.Context, d RouterDeps) http.Handler {
	r := chi.NewRouter()

	r.Use(chimw.RequestID)
	r.Use(middleware.Recover(d.Log))
	r.Use(middleware.Logging(d.Log))

	ipKey := middleware.ClientIPKey(d.TrustProxy)
	userKey := middleware.UserIDKey()

	// Rate limiters matching architecture.md section 11.
	registerIPLimit := middleware.NewRateLimiter(ctx, middleware.PerHour(10), 10, 2*time.Hour)
	codeMinUserLimit := middleware.NewRateLimiter(ctx, middleware.PerMinute(10), 10, 15*time.Minute)
	codeHourUserLimit := middleware.NewRateLimiter(ctx, middleware.PerHour(30), 30, 2*time.Hour)
	codeMinIPLimit := middleware.NewRateLimiter(ctx, middleware.PerMinute(10), 10, 15*time.Minute)
	codeHourIPLimit := middleware.NewRateLimiter(ctx, middleware.PerHour(30), 30, 2*time.Hour)
	momentHourLimit := middleware.NewRateLimiter(ctx, middleware.PerHour(60), 20, 2*time.Hour)
	generalUserLimit := middleware.NewRateLimiter(ctx, middleware.PerMinute(120), 60, 15*time.Minute)
	mediaIPLimit := middleware.NewRateLimiter(ctx, middleware.PerMinute(240), 120, 15*time.Minute)
	healthIPLimit := middleware.NewRateLimiter(ctx, middleware.PerMinute(120), 60, 15*time.Minute)

	legalHandler := d.Legal
	if legalHandler == nil {
		legalHandler = handler.NewLegalHandler("", 90)
	}

	r.With(middleware.RateLimit(
		middleware.LimitRule{Limiter: healthIPLimit, KeyFunc: ipKey},
	)).Get("/healthz", d.Health.Check)

	r.With(middleware.RateLimit(
		middleware.LimitRule{Limiter: healthIPLimit, KeyFunc: ipKey},
	)).Get("/privacy", legalHandler.PrivacyPolicy)

	r.With(middleware.RateLimit(
		middleware.LimitRule{Limiter: healthIPLimit, KeyFunc: ipKey},
	)).Get("/privacy-policy", legalHandler.PrivacyPolicy)

	r.Route("/v1", func(r chi.Router) {
		// Public endpoints
		r.With(middleware.RateLimit(
			middleware.LimitRule{Limiter: healthIPLimit, KeyFunc: ipKey},
		)).Get("/healthz", d.Health.Check)
		r.With(middleware.RateLimit(
			middleware.LimitRule{Limiter: healthIPLimit, KeyFunc: ipKey},
		)).Get("/privacy", legalHandler.PrivacyPolicy)
		r.With(middleware.RateLimit(
			middleware.LimitRule{Limiter: mediaIPLimit, KeyFunc: ipKey},
		)).Get("/media/*", d.Media.Serve)

		r.With(middleware.RateLimit(
			middleware.LimitRule{Limiter: registerIPLimit, KeyFunc: ipKey},
		)).Post("/users", d.Users.Register)

		// WebSocket endpoint (strictly requires Authorization: Bearer header, never ?token=)
		r.With(
			middleware.Auth(d.Auth, false),
			middleware.RateLimit(middleware.LimitRule{Limiter: generalUserLimit, KeyFunc: userKey}),
		).Get("/ws", d.WS.Connect)

		// Authenticated REST endpoints
		r.Group(func(r chi.Router) {
			r.Use(chimw.Timeout(30 * time.Second))
			r.Use(middleware.Auth(d.Auth, false))
			r.Use(middleware.RateLimit(middleware.LimitRule{Limiter: generalUserLimit, KeyFunc: userKey}))

			r.Get("/me", d.Users.GetMe)
			r.Patch("/me", d.Users.UpdateMe)
			r.Put("/me/avatar", d.Users.UploadAvatar)
			r.Delete("/me/avatar", d.Users.DeleteAvatar)
			r.Put("/me/push-token", d.Users.UpdatePushToken)
			r.Delete("/me", d.Users.DeleteMe)

			r.Post("/invite-code/regenerate", d.Pairs.RegenerateInviteCode)

			r.With(middleware.RateLimit(
				middleware.LimitRule{Limiter: codeMinUserLimit, KeyFunc: userKey},
				middleware.LimitRule{Limiter: codeHourUserLimit, KeyFunc: userKey},
				middleware.LimitRule{Limiter: codeMinIPLimit, KeyFunc: ipKey},
				middleware.LimitRule{Limiter: codeHourIPLimit, KeyFunc: ipKey},
			)).Post("/pair-requests", d.Pairs.CreatePairRequest)

			r.Get("/pair-requests/current", d.Pairs.GetCurrentPairRequest)
			r.Post("/pair-requests/{id}/accept", d.Pairs.AcceptPairRequest)
			r.Post("/pair-requests/{id}/decline", d.Pairs.DeclinePairRequest)
			r.Delete("/pair-requests/{id}", d.Pairs.CancelPairRequest)

			r.Get("/pair", d.Pairs.GetPair)
			r.Patch("/pair", d.Pairs.UpdatePair)
			r.Delete("/pair", d.Pairs.Unpair)

			r.With(middleware.RateLimit(
				middleware.LimitRule{Limiter: momentHourLimit, KeyFunc: userKey},
			)).Post("/moments", d.Moments.CreateMoment)

			r.Put("/moments/{id}/reaction", d.Moments.SetReaction)
			r.Delete("/moments/{id}/reaction", d.Moments.DeleteReaction)

			r.Put("/mood", d.Moods.SetMood)
			r.Delete("/mood", d.Moods.DeleteMood)

			r.Get("/widget", d.Pairs.GetWidget)
		})
	})

	return r
}
