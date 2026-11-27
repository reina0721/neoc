// Package httpbinding 将 IAM 用例绑定到 HTTP 协议。
package httpbinding

import (
	"errors"
	"net/http"
	"strings"

	"github.com/rin721/go-scaffold-template/internal/console/modules/iam/binding/http/contract"
	"github.com/rin721/go-scaffold-template/internal/console/modules/iam/model"
	"github.com/rin721/go-scaffold-template/internal/console/modules/iam/repo"
	"github.com/rin721/go-scaffold-template/internal/console/modules/iam/service"
	permissioncatalog "github.com/rin721/go-scaffold-template/internal/permission"
	"github.com/rin721/go-scaffold-template/pkg/httpx"
)

type Handler struct {
	service        *service.Service
	allowedOrigins map[string]struct{}
}

func NewHandler(iam *service.Service, allowedOrigins []string) (*Handler, error) {
	if iam == nil {
		return nil, errors.New("iam HTTP service is nil")
	}
	values := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		values[origin] = struct{}{}
	}
	return &Handler{service: iam, allowedOrigins: values}, nil
}

func (h *Handler) originAllowed(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return false
	}
	if httpx.SameOrigin(r, origin) {
		return true
	}
	_, ok := h.allowedOrigins[origin]
	return ok
}

func preferencesFromModel(value model.UserPreferences) contract.PreferencesResponse {
	return contract.PreferencesResponse{
		Language: string(value.Language), TimeZone: string(value.TimeZone),
		ThemeMode: string(value.ThemeMode), ThemePreset: string(value.ThemePreset),
		Density: string(value.Density), ReduceMotion: value.ReduceMotion,
		Notifications: contract.PreferencesNotificationsResponse{
			EmailDigest: value.Notifications.EmailDigest, InApp: value.Notifications.InApp,
			ShowSummaries: value.Notifications.ShowSummaries, DailySummary: value.Notifications.DailySummary,
		},
	}
}

func accountOutput(v model.Account) contract.AccountResponse {
	return contract.AccountResponse{
		ID:                 v.ID,
		Username:           v.Username,
		DisplayName:        v.DisplayName,
		Nickname:           v.Nickname,
		Bio:                v.Bio,
		BirthDate:          v.BirthDate,
		Status:             v.Status,
		Archived:           v.Archived,
		MustChangePassword: v.MustChangePassword,
		SecurityRevision:   v.SecurityRevision,
		Version:            v.Version,
	}
}

func accountDetailOutput(v service.AccountDetailView) contract.AccountDetailResponse {
	roles := make([]contract.RoleResponse, len(v.Roles))
	for index, role := range v.Roles {
		roles[index] = roleOutput(role)
	}
	return contract.AccountDetailResponse{
		Account: accountOutput(v.Account), Roles: roles,
		AuthorizationRevision: v.AuthorizationRevision,
		ActiveSessionCount:    v.ActiveSessionCount, TotalSessionCount: v.TotalSessionCount,
		ActiveAPITokenCount: v.ActiveAPITokenCount,
		CreatedAt:           v.Account.CreatedAt, UpdatedAt: v.Account.UpdatedAt,
	}
}

func roleOutput(v model.Role) contract.RoleResponse {
	return contract.RoleResponse{
		ID:          v.ID,
		Code:        v.Code,
		Name:        v.Name,
		Description: v.Description,
		Active:      v.Active,
		Archived:    v.Archived,
		System:      v.System,
		Version:     v.Version,
	}
}

func permissionOutput(v permissioncatalog.Definition) contract.PermissionResponse {
	return contract.PermissionResponse{Key: string(v.Key), OwnerModuleID: string(v.OwnerModuleID), DescriptionMessageID: v.DescriptionMessageID, Risk: v.Risk}
}

func roleDetailOutput(v service.RoleDetailView) contract.RoleDetailResponse {
	permissions := make([]contract.PermissionResponse, len(v.Permissions))
	for index, permission := range v.Permissions {
		permissions[index] = permissionOutput(permission)
	}
	return contract.RoleDetailResponse{
		Role: roleOutput(v.Role), Permissions: permissions,
		AuthorizationRevision: v.AuthorizationRevision, AssignedAccountCount: v.AssignedAccountCount,
		OwnerModuleCount: v.OwnerModuleCount, ElevatedPermissionCount: v.ElevatedPermissionCount,
		CriticalPermissionCount: v.CriticalPermissionCount,
		CreatedAt:               v.Role.CreatedAt, UpdatedAt: v.Role.UpdatedAt,
	}
}

func accountRolesOutput(v service.AccountRolesView) contract.AccountRolesResponse {
	return contract.AccountRolesResponse{AccountID: v.AccountID, AccountVersion: v.AccountVersion, AuthorizationRevision: v.AuthorizationRevision, RoleIDs: v.RoleIDs}
}

func rolePermissionsOutput(v service.RolePermissionsView) contract.RolePermissionsResponse {
	return contract.RolePermissionsResponse{RoleID: v.RoleID, RoleVersion: v.RoleVersion, AuthorizationRevision: v.AuthorizationRevision, PermissionKeys: v.PermissionKeys}
}

func assignmentOutput(id string, v service.AssignmentResult) contract.AssignmentResponse {
	return contract.AssignmentResponse{EntityID: id, EntityVersion: v.EntityVersion, AuthorizationRevision: v.AuthorizationRevision, Added: v.Added, Removed: v.Removed}
}

func apiTokenViewOutput(v service.ApiTokenView) contract.ApiTokenResponse {
	return contract.ApiTokenResponse{ID: v.ID, Name: v.Name, Description: v.Description, Scopes: v.Scopes, ExpiresAt: v.ExpiresAt, RevokedAt: v.RevokedAt, DisabledAt: v.DisabledAt, CreatedAt: v.CreatedAt, LastUsed: v.LastUsed, Status: v.Status}
}

func apiTokenIssuedOutput(v service.ApiTokenIssued) contract.ApiTokenIssuedResponse {
	return contract.ApiTokenIssuedResponse{ID: v.ID, Name: v.Name, Description: v.Description, Scopes: v.Scopes, ExpiresAt: v.ExpiresAt, RevokedAt: v.RevokedAt, DisabledAt: v.DisabledAt, CreatedAt: v.CreatedAt, LastUsed: v.LastUsed, Status: v.Status, Secret: v.Secret}
}

func serviceError(err error) error {
	var mfaRequired *service.MFARequiredError
	switch {
	case errors.As(err, &mfaRequired):
		return statusError(http.StatusConflict, "mfa_required", err)
	case errors.Is(err, model.ErrInvalidUsername), errors.Is(err, model.ErrInvalidName), errors.Is(err, model.ErrInvalidPassword), errors.Is(err, model.ErrInvalidProfile), errors.Is(err, model.ErrInvalidConfirmation), errors.Is(err, model.ErrInvalidTime), errors.Is(err, model.ErrInvalidPreferences), errors.Is(err, service.ErrInvalidQuery):
		return statusError(http.StatusBadRequest, "invalid_request", err)
	case errors.Is(err, service.ErrInvalidCredentials), errors.Is(err, service.ErrMFAInvalidCode), errors.Is(err, service.ErrMFAChallengeInvalid):
		return statusError(http.StatusUnauthorized, "invalid_credentials", err)
	case errors.Is(err, service.ErrAccountLocked):
		return statusError(http.StatusTooManyRequests, "account_locked", err)
	case errors.Is(err, service.ErrAccountDisabled):
		return statusError(http.StatusForbidden, "account_disabled", err)
	case errors.Is(err, service.ErrApiTokenScopeNotOwned):
		return statusError(http.StatusForbidden, "api_token_scope_not_owned", err)
	case errors.Is(err, service.ErrIdempotencyConflict):
		return statusError(http.StatusConflict, "idempotency_conflict", err)
	case errors.Is(err, service.ErrIdempotencyInProgress):
		return statusError(http.StatusConflict, "idempotency_in_progress", err)
	case errors.Is(err, service.ErrSetupClosed), errors.Is(err, model.ErrOwnerInvariant), errors.Is(err, service.ErrImmutableOwner), errors.Is(err, service.ErrUnknownPermission), errors.Is(err, service.ErrVersionConflict), errors.Is(err, service.ErrPasswordReused), errors.Is(err, service.ErrMFANotBound), errors.Is(err, service.ErrApiTokenLimit), repo.IsDuplicate(err), repo.IsConflict(err):
		return statusError(http.StatusConflict, "conflict", err)
	case repo.IsNotFound(err):
		return statusError(http.StatusNotFound, "not_found", err)
	default:
		return statusError(http.StatusInternalServerError, "internal_server_error", err)
	}
}

func statusError(status int, code string, err error) error {
	return &httpx.StatusError{StatusCode: status, Code: code, Message: code, Err: err}
}
