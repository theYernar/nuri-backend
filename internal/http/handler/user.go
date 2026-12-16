package handler

import (
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/theYernar/nuri-backend/internal/domain"
	"github.com/theYernar/nuri-backend/internal/media"
	"github.com/theYernar/nuri-backend/internal/service"
)

type UserHandler struct {
	log            *slog.Logger
	users          *service.UserService
	signer         *media.Signer
	maxUploadBytes int64
}

func NewUserHandler(log *slog.Logger, users *service.UserService, signer *media.Signer, maxUploadBytes int64) *UserHandler {
	return &UserHandler{
		log:            log,
		users:          users,
		signer:         signer,
		maxUploadBytes: maxUploadBytes,
	}
}

func (h *UserHandler) Register(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name      string          `json:"name"`
		Platform  domain.Platform `json:"platform"`
		Timezone  string          `json:"timezone"`
		PushToken *string         `json:"push_token"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, r, h.log, err)
		return
	}

	res, err := h.users.Register(r.Context(), service.RegisterInput{
		Name:      body.Name,
		Platform:  body.Platform,
		Timezone:  body.Timezone,
		PushToken: body.PushToken,
	})
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"token":       res.Token,
		"user":        toUserDTO(res.User, h.signer),
		"invite_code": domain.FormatInviteCode(res.InviteCode),
	})
}

func (h *UserHandler) GetMe(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	me, err := h.users.GetMe(r.Context(), u.ID)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user":         toUserDTO(me.User, h.signer),
		"state":        me.State,
		"invite_code":  formatInviteCodePtr(me.User.InviteCode),
		"pair_id":      me.User.PairID,
		"pair_request": toPairRequestDTO(me.PairRequest, h.signer),
	})
}

func (h *UserHandler) UpdateMe(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	var body struct {
		Name     *string `json:"name"`
		Timezone *string `json:"timezone"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, r, h.log, err)
		return
	}

	updated, err := h.users.UpdateProfile(r.Context(), u.ID, service.UpdateProfileInput{
		Name:     body.Name,
		Timezone: body.Timezone,
	})
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user": toUserDTO(*updated, h.signer),
	})
}

func (h *UserHandler) UploadAvatar(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	data, err := readMultipartFile(w, r, "file", h.maxUploadBytes)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}

	updated, err := h.users.UploadAvatar(r.Context(), u.ID, data)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user": toUserDTO(*updated, h.signer),
	})
}

func (h *UserHandler) DeleteAvatar(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	updated, err := h.users.DeleteAvatar(r.Context(), u.ID)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user": toUserDTO(*updated, h.signer),
	})
}

func (h *UserHandler) UpdatePushToken(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	var body struct {
		PushToken string          `json:"push_token"`
		Platform  domain.Platform `json:"platform"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, r, h.log, err)
		return
	}

	if err := h.users.UpdatePushToken(r.Context(), u.ID, body.PushToken, body.Platform); err != nil {
		writeError(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *UserHandler) DeleteMe(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	if err := h.users.DeleteAccount(r.Context(), u.ID); err != nil {
		writeError(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func readMultipartFile(w http.ResponseWriter, r *http.Request, field string, maxBytes int64) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+64*1024)
	if err := r.ParseMultipartForm(maxBytes + 64*1024); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, domain.ErrPayloadTooLarge
		}
		return nil, domain.NewValidationError("invalid multipart form data")
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	f, _, err := r.FormFile(field)
	if err != nil {
		if errors.Is(err, http.ErrMissingFile) {
			return nil, domain.NewValidationError("file field is required")
		}
		return nil, domain.NewValidationError("failed to read uploaded file")
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, domain.ErrPayloadTooLarge
		}
		return nil, domain.NewValidationError("failed to read uploaded file")
	}
	if int64(len(data)) > maxBytes {
		return nil, domain.ErrPayloadTooLarge
	}
	return data, nil
}
