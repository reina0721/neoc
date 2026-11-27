// Package httpbinding 通过项目 HTTP 边界发布 Auth 低敏审计查询能力。
package httpbinding

import (
	"errors"
	"net/http"
	"time"

	"github.com/rin721/go-scaffold-template/internal/console/modules/auth/binding/http/contract"
	authservice "github.com/rin721/go-scaffold-template/internal/console/modules/auth/service"
	"github.com/rin721/go-scaffold-template/pkg/httpx"
)

// Handler 是 Auth 审计查询的 typed HTTP handler。
type Handler struct {
	service *authservice.Service
}

func NewHandler(authService *authservice.Service) (*Handler, error) {
	if authService == nil {
		return nil, errors.New("auth HTTP service is nil")
	}
	return &Handler{service: authService}, nil
}

func serviceError(err error) error {
	if errors.Is(err, authservice.ErrAuditEventNotFound) {
		return &httpx.StatusError{StatusCode: http.StatusNotFound, Code: "not_found", Message: "not_found", Err: err}
	}
	if errors.Is(err, authservice.ErrAuditCursorInvalid) {
		return &httpx.StatusError{StatusCode: http.StatusBadRequest, Code: "invalid_cursor", Message: "invalid_cursor", Err: err}
	}
	return &httpx.StatusError{StatusCode: http.StatusInternalServerError, Code: "internal_server_error", Message: "internal_server_error", Err: err}
}

func parseOptionalTime(value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil, httpx.NewProtocolProblemError(nil, &httpx.StatusError{StatusCode: http.StatusBadRequest, Code: "invalid_argument", Message: "invalid_argument", Err: err})
	}
	return &parsed, nil
}

func (handler *Handler) queryFilter(input *contract.AuditListInput) (authservice.AuditQueryFilter, error) {
	var filter authservice.AuditQueryFilter
	filter.CorrelationID = input.CorrelationID
	filter.Operation = input.Operation
	filter.Action = input.Action
	filter.Outcome = input.Outcome
	filter.ActorKind = input.ActorKind
	filter.SubjectHash = input.SubjectHash
	filter.ResourceType = input.ResourceType
	since, err := parseOptionalTime(input.Since)
	if err != nil {
		return authservice.AuditQueryFilter{}, err
	}
	until, err := parseOptionalTime(input.Until)
	if err != nil {
		return authservice.AuditQueryFilter{}, err
	}
	filter.Since = since
	filter.Until = until
	return filter, nil
}
