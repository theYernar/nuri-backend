package domain

import (
	"errors"
	"net/http"
)

// AppError represents a structured domain error mapped directly to an HTTP response.
type AppError struct {
	Code       string
	HTTPStatus int
	Message    string
}

func (e *AppError) Error() string {
	return e.Code + ": " + e.Message
}

func NewValidationError(msg string) *AppError {
	return &AppError{
		Code:       CodeValidation,
		HTTPStatus: http.StatusBadRequest,
		Message:    msg,
	}
}

const (
	CodeUnauthorized        = "UNAUTHORIZED"
	CodeValidation          = "VALIDATION"
	CodeInviteCodeNotFound  = "INVITE_CODE_NOT_FOUND"
	CodeInviteCodeOwn       = "INVITE_CODE_OWN"
	CodeAlreadyPaired       = "ALREADY_PAIRED"
	CodePartnerAlreadyPair  = "PARTNER_ALREADY_PAIRED"
	CodeAlreadyHasRequest   = "ALREADY_HAS_REQUEST"
	CodeCodeBusy            = "CODE_BUSY"
	CodeRequestNotFound     = "REQUEST_NOT_FOUND"
	CodeNotPaired           = "NOT_PAIRED"
	CodeMomentNotFound      = "MOMENT_NOT_FOUND"
	CodePayloadTooLarge     = "PAYLOAD_TOO_LARGE"
	CodeUnsupportedMedia    = "UNSUPPORTED_MEDIA"
	CodeRateLimited         = "RATE_LIMITED"
	CodeInternal            = "INTERNAL"
)

var (
	ErrUnauthorized        = &AppError{Code: CodeUnauthorized, HTTPStatus: http.StatusUnauthorized, Message: "missing or invalid device token"}
	ErrInviteCodeNotFound  = &AppError{Code: CodeInviteCodeNotFound, HTTPStatus: http.StatusNotFound, Message: "invite code not found or already used"}
	ErrInviteCodeOwn       = &AppError{Code: CodeInviteCodeOwn, HTTPStatus: http.StatusBadRequest, Message: "cannot use your own invite code"}
	ErrAlreadyPaired       = &AppError{Code: CodeAlreadyPaired, HTTPStatus: http.StatusConflict, Message: "you are already paired"}
	ErrPartnerAlreadyPair  = &AppError{Code: CodePartnerAlreadyPair, HTTPStatus: http.StatusConflict, Message: "partner is already paired"}
	ErrAlreadyHasRequest   = &AppError{Code: CodeAlreadyHasRequest, HTTPStatus: http.StatusConflict, Message: "you already have an active pair request"}
	ErrCodeBusy            = &AppError{Code: CodeCodeBusy, HTTPStatus: http.StatusConflict, Message: "this invite code already has a pending request"}
	ErrRequestNotFound     = &AppError{Code: CodeRequestNotFound, HTTPStatus: http.StatusNotFound, Message: "pair request not found, expired, or already handled"}
	ErrNotPaired           = &AppError{Code: CodeNotPaired, HTTPStatus: http.StatusConflict, Message: "action requires an active pair"}
	ErrMomentNotFound      = &AppError{Code: CodeMomentNotFound, HTTPStatus: http.StatusNotFound, Message: "moment not found or no longer active"}
	ErrPayloadTooLarge     = &AppError{Code: CodePayloadTooLarge, HTTPStatus: http.StatusRequestEntityTooLarge, Message: "file exceeds maximum allowed size"}
	ErrUnsupportedMedia    = &AppError{Code: CodeUnsupportedMedia, HTTPStatus: http.StatusUnsupportedMediaType, Message: "unsupported media type; allowed: JPEG, PNG, WebP"}
	ErrRateLimited         = &AppError{Code: CodeRateLimited, HTTPStatus: http.StatusTooManyRequests, Message: "rate limit exceeded, try again later"}
	ErrInternal            = &AppError{Code: CodeInternal, HTTPStatus: http.StatusInternalServerError, Message: "internal server error"}
)

func AsAppError(err error) (*AppError, bool) {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr, true
	}
	return nil, false
}
