package middleware

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/theYernar/nuri-backend/internal/domain"
)

type ctxKey int

const (
	userCtxKey ctxKey = iota
)

type UserAuthenticator interface {
	AuthenticateToken(ctx context.Context, tokenHash []byte) (*domain.User, error)
	TouchLastSeen(ctx context.Context, userID uuid.UUID)
}

func UserFromContext(ctx context.Context) (*domain.User, bool) {
	u, ok := ctx.Value(userCtxKey).(*domain.User)
	return u, ok && u != nil
}

func WithUser(ctx context.Context, u *domain.User) context.Context {
	return context.WithValue(ctx, userCtxKey, u)
}

func Auth(auth UserAuthenticator, allowQueryToken bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := extractBearerToken(r.Header.Get("Authorization"))
			if raw == "" && allowQueryToken {
				raw = strings.TrimSpace(r.URL.Query().Get("token"))
			}
			if raw == "" {
				writeAppError(w, domain.ErrUnauthorized)
				return
			}

			user, err := auth.AuthenticateToken(r.Context(), domain.HashDeviceToken(raw))
			if err != nil {
				if appErr, ok := domain.AsAppError(err); ok {
					writeAppError(w, appErr)
					return
				}
				writeAppError(w, domain.ErrInternal)
				return
			}

			if time.Since(user.LastSeenAt) > 5*time.Minute {
				auth.TouchLastSeen(r.Context(), user.ID)
			}

			next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), user)))
		})
	}
}

func extractBearerToken(header string) string {
	if header == "" {
		return ""
	}
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

func writeAppError(w http.ResponseWriter, appErr *domain.AppError) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(appErr.HTTPStatus)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{
			"code":    appErr.Code,
			"message": appErr.Message,
		},
	})
}
