package httpbinding

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/rin721/go-scaffold-template/internal/console/modules/iam/binding/http/contract"
	"github.com/rin721/go-scaffold-template/internal/console/modules/iam/model"
	"github.com/rin721/go-scaffold-template/internal/console/modules/iam/repo"
	"github.com/rin721/go-scaffold-template/internal/console/modules/iam/service"
	permissioncatalog "github.com/rin721/go-scaffold-template/internal/permission"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
	"github.com/rin721/go-scaffold-template/pkg/httpx"
)

func batchResultOutputFrom(result service.BatchResult) contract.BatchResultOutput {
	return contract.BatchResultOutput{RequestedCount: result.RequestedCount, ProcessedCount: result.ProcessedCount, Succeeded: result.Succeeded, Failed: result.Failed, CorrelationID: result.CorrelationID}
}

// accountFilter 把账号列表 HTTP 过滤参数转换为 repo typed 过滤条件；
// 空参数保持与既有无过滤语义一致。
func accountFilter(input *contract.AccountsListInput) repo.AccountFilter {
	filter := repo.AccountFilter{Query: input.Query, RoleID: input.RoleID, Sort: input.Sort}
	if status := input.Status.Pointer(); status != nil {
		filter.Status = *status
	}
	if archived := input.Archived.Pointer(); archived != nil {
		filter.Archived = archived
	}
	return filter
}

func loginResultBodyFrom(session service.Session) contract.LoginResultBody {
	return contract.LoginResultBody{Identity: sessionOutput(session).Identity, CSRFToken: session.CSRFToken, CreatedAt: session.CreatedAt, IdleExpiresAt: session.IdleExpiresAt, AbsoluteExpiresAt: session.AbsoluteExpiresAt}
}

func problem(ctx context.Context, err error) error {
	return httpx.NewProtocolProblemError(ctx, serviceError(err))
}

func (handler *Handler) RequireOrigin(ctx huma.Context, next func(huma.Context)) {
	request, writer := humabinding.UnwrapHTTP(ctx)
	if handler == nil || !handler.originAllowed(request) {
		httpx.WriteProblem(writer, request, statusError(http.StatusForbidden, "origin_rejected", nil))
		return
	}
	next(ctx)
}

func (handler *Handler) RequireMutation(ctx huma.Context, next func(huma.Context)) {
	request, writer := humabinding.UnwrapHTTP(ctx)
	id, _, ok := service.SessionFromContext(request.Context())
	if !ok || handler == nil || !handler.originAllowed(request) || handler.service.ValidateCSRF(request.Context(), id, request.Header.Get("X-CSRF-Token")) != nil {
		httpx.WriteProblem(writer, request, statusError(http.StatusForbidden, "csrf_rejected", nil))
		return
	}
	next(ctx)
}

func sessionEnvelope(v service.Session) *contract.SessionOutputEnvelope {
	return &contract.SessionOutputEnvelope{SetCookie: sessionCookie(v.ID), CacheControl: "no-store", Body: sessionOutput(v)}
}

func sessionCookie(id string) string {
	return (&http.Cookie{Name: service.SessionCookieName, Value: id, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}).String()
}

func expiredCookie() string {
	return (&http.Cookie{Name: service.SessionCookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}).String()
}

func jsonEnvelope[T any](body T) *contract.JsonOutput[T] {
	return &contract.JsonOutput[T]{CacheControl: "no-store", Body: body}
}

func sessionOutput(v service.Session) contract.SessionResponse {
	return contract.SessionResponse{Identity: contract.IdentityResponse{
		AccountID:          v.Identity.AccountID,
		Username:           v.Identity.Username,
		DisplayName:        v.Identity.DisplayName,
		Nickname:           v.Identity.Nickname,
		Bio:                v.Identity.Bio,
		BirthDate:          v.Identity.BirthDate,
		Permissions:        v.Identity.Permissions,
		MustChangePassword: v.Identity.MustChangePassword,
		SecurityRevision:   v.Identity.SecurityRevision,
	}, CSRFToken: v.CSRFToken, CreatedAt: v.CreatedAt, IdleExpiresAt: v.IdleExpiresAt, AbsoluteExpiresAt: v.AbsoluteExpiresAt}
}

// HumaRegistration 将真实 IAM 处理器绑定到当代 HTTP 路由。
func HumaRegistration(handler *Handler) humabinding.Registration {
	return func(api huma.API) { contract.Register(api, handler) }
}

func (handler *Handler) Setup(ctx context.Context, in *contract.SetupInput) (*contract.SessionOutputEnvelope, error) {
	v, err := handler.service.Setup(ctx, in.Body.SetupToken, in.Body.Username, in.Body.DisplayName, in.Body.Password)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return sessionEnvelope(v), nil
}

func (handler *Handler) Login(ctx context.Context, in *contract.LoginInput) (*contract.LoginResultEnvelope, error) {
	v, err := handler.service.Login(ctx, in.Body.Username, in.Body.Password)
	var mfaRequired *service.MFARequiredError
	if errors.As(err, &mfaRequired) {
		return &contract.LoginResultEnvelope{CacheControl: "no-store", Body: contract.LoginResultBody{MFARequired: true, ChallengeID: mfaRequired.ChallengeID}}, nil
	}
	if err != nil {
		return nil, problem(ctx, err)
	}
	return &contract.LoginResultEnvelope{SetCookie: sessionCookie(v.ID), CacheControl: "no-store", Body: loginResultBodyFrom(v)}, nil
}

func (handler *Handler) Session(ctx context.Context, _ *struct{}) (*contract.SessionOutputEnvelope, error) {
	id, current, ok := service.SessionFromContext(ctx)
	if !ok {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", nil))
	}
	csrf, err := handler.service.RotateCSRF(ctx, id)
	if err != nil {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", err))
	}
	current.CSRFToken = csrf
	return sessionEnvelope(current), nil
}

func (handler *Handler) Logout(ctx context.Context, _ *contract.OriginInput) (*contract.LogoutOutput, error) {
	id, _, _ := service.SessionFromContext(ctx)
	if err := handler.service.Logout(ctx, id); err != nil {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusInternalServerError, "internal_server_error", err))
	}
	return &contract.LogoutOutput{SetCookie: expiredCookie()}, nil
}

func (handler *Handler) ChangePassword(ctx context.Context, in *contract.ChangePasswordInput) (*contract.EmptyOutput, error) {
	_, current, _ := service.SessionFromContext(ctx)
	if err := handler.service.ChangePassword(ctx, current.Identity.AccountID, in.Body.CurrentPassword, in.Body.NewPassword); err != nil {
		return nil, problem(ctx, err)
	}
	return &contract.EmptyOutput{}, nil
}

func (handler *Handler) SelfProfileUpdate(ctx context.Context, in *contract.UpdateSelfProfileInput) (*contract.JsonOutput[contract.ProfileResponse], error) {
	_, current, _ := service.SessionFromContext(ctx)
	updated, err := handler.service.UpdateSelfProfile(ctx, current.Identity.AccountID, in.Body.ExpectedVersion, in.Body.Nickname, in.Body.Bio, in.Body.BirthDate)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(contract.ProfileResponse{Username: updated.Username, Nickname: updated.Nickname, Bio: updated.Bio, BirthDate: updated.BirthDate, Version: updated.Version}), nil
}

func (handler *Handler) SelfPreferences(ctx context.Context, _ *struct{}) (*contract.JsonOutput[contract.PreferencesResponse], error) {
	_, current, _ := service.SessionFromContext(ctx)
	value, err := handler.service.SelfPreferences(ctx, current.Identity.AccountID)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(preferencesFromModel(value)), nil
}

func (handler *Handler) SelfPreferencesWrite(ctx context.Context, in *contract.UpdatePreferencesInput) (*contract.JsonOutput[contract.PreferencesResponse], error) {
	_, current, _ := service.SessionFromContext(ctx)
	updates := model.UserPreferences{
		Language: model.PreferenceLanguage(in.Body.Language), TimeZone: model.PreferenceTimeZone(in.Body.TimeZone),
		ThemeMode: model.PreferenceThemeMode(in.Body.ThemeMode), ThemePreset: model.PreferenceThemePreset(in.Body.ThemePreset),
		Density: model.PreferenceDensity(in.Body.Density), ReduceMotion: in.Body.ReduceMotion != nil && *in.Body.ReduceMotion,
	}
	var notifications *service.NotificationUpdate
	if in.Body.Notifications != nil {
		notifications = &service.NotificationUpdate{
			EmailDigest:   in.Body.Notifications.EmailDigest,
			InApp:         in.Body.Notifications.InApp,
			ShowSummaries: in.Body.Notifications.ShowSummaries,
			DailySummary:  in.Body.Notifications.DailySummary,
		}
	}
	value, err := handler.service.UpdateSelfPreferences(ctx, current.Identity.AccountID, updates, notifications)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(preferencesFromModel(value)), nil
}

func (handler *Handler) SelfArchive(ctx context.Context, _ *contract.SelfArchiveInput) (*contract.SelfArchiveBeginOutput, error) {
	_, current, _ := service.SessionFromContext(ctx)
	confirmationID, err := handler.service.BeginSelfArchive(ctx, current.Identity.AccountID)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return &contract.SelfArchiveBeginOutput{ConfirmationID: confirmationID}, nil
}

func (handler *Handler) SelfArchiveConfirm(ctx context.Context, in *contract.SelfArchiveInput) (*contract.EmptyOutput, error) {
	_, current, _ := service.SessionFromContext(ctx)
	if err := handler.service.ConfirmSelfArchive(ctx, current.Identity.AccountID, in.Body.ConfirmationID); err != nil {
		return nil, problem(ctx, err)
	}
	return &contract.EmptyOutput{}, nil
}

func (handler *Handler) SessionList(ctx context.Context, in *contract.SessionListInput) (*contract.JsonOutput[contract.ListResponse[contract.SessionInfoResponse]], error) {
	accountID := in.AccountID
	if accountID == "" {
		_, current, ok := service.SessionFromContext(ctx)
		if !ok {
			return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", nil))
		}
		accountID = current.Identity.AccountID
	}
	result, err := handler.service.ListSessionsSorted(ctx, accountID, in.Offset, in.Limit, service.SessionListStatus(in.Status), in.Sort)
	if err != nil {
		return nil, problem(ctx, err)
	}
	output := make([]contract.SessionInfoResponse, len(result.Items))
	for index, item := range result.Items {
		output[index] = contract.SessionInfoResponse{
			IDHash: item.IDHash, AccountID: item.AccountID,
			CreatedAt: item.CreatedAt, LastSeenAt: item.LastSeenAt,
			IdleExpiresAt: item.IdleExpiresAt, AbsoluteExpiresAt: item.AbsoluteExpiresAt,
			RevokedAt: item.RevokedAt,
		}
	}
	return jsonEnvelope(contract.ListResponse[contract.SessionInfoResponse]{Items: output, Offset: result.Offset, Limit: result.Limit, Total: result.Total}), nil
}

func (handler *Handler) SessionRevoke(ctx context.Context, in *contract.SessionRevokeInput) (*contract.EmptyOutput, error) {
	_, current, ok := service.SessionFromContext(ctx)
	if !ok {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", nil))
	}
	accountID := in.AccountID
	if accountID == "" {
		accountID = current.Identity.AccountID
	}
	if _, err := handler.service.RevokeSessions(ctx, accountID, in.Body.IDHashes); err != nil {
		return nil, problem(ctx, err)
	}
	return &contract.EmptyOutput{}, nil
}

func (handler *Handler) Accounts(ctx context.Context, in *contract.AccountsListInput) (*contract.JsonOutput[contract.ListResponse[contract.AccountResponse]], error) {
	result, err := handler.service.ListAccounts(ctx, in.Offset, in.Limit, accountFilter(in))
	if err != nil {
		return nil, problem(ctx, err)
	}
	items := make([]contract.AccountResponse, len(result.Items))
	for i, item := range result.Items {
		items[i] = accountOutput(item)
	}
	return jsonEnvelope(contract.ListResponse[contract.AccountResponse]{Items: items, Offset: result.Offset, Limit: result.Limit, Total: result.Total}), nil
}

func (handler *Handler) AccountRead(ctx context.Context, in *contract.IdInput) (*contract.JsonOutput[contract.AccountDetailResponse], error) {
	result, err := handler.service.AccountDetail(ctx, in.ID)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(accountDetailOutput(result)), nil
}

func (handler *Handler) CreateAccount(ctx context.Context, in *contract.CreateAccountInput) (*contract.JsonOutput[contract.AccountResponse], error) {
	item, err := handler.service.CreateAccount(ctx, in.Body.Username, in.Body.DisplayName, in.Body.Password)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(accountOutput(item)), nil
}

func (handler *Handler) AccountStatus(ctx context.Context, in *contract.StatusInput) (*contract.EmptyOutput, error) {
	if err := handler.service.SetAccountStatus(ctx, in.ID, in.Body.Status); err != nil {
		return nil, problem(ctx, err)
	}
	return &contract.EmptyOutput{}, nil
}

func (handler *Handler) AccountUpdate(ctx context.Context, in *contract.UpdateAccountInput) (*contract.EmptyOutput, error) {
	if err := handler.service.UpdateAccountInfo(ctx, in.ID, in.Body.ExpectedAccountVersion, in.Body.DisplayName); err != nil {
		return nil, problem(ctx, err)
	}
	return &contract.EmptyOutput{}, nil
}

func (handler *Handler) AccountArchive(ctx context.Context, in *contract.ArchiveInput) (*contract.EmptyOutput, error) {
	if err := handler.service.ArchiveAccount(ctx, in.ID); err != nil {
		return nil, problem(ctx, err)
	}
	return &contract.EmptyOutput{}, nil
}

func (handler *Handler) AccountStatusBatch(ctx context.Context, in *contract.BatchAccountInput) (*contract.JsonOutput[contract.BatchResultOutput], error) {
	correlationID, _ := httpx.RequestIDFromContext(ctx)
	result, err := handler.service.BatchSetAccountStatusIdempotent(ctx, in.IdempotencyKey, correlationID, in.Body.AccountIDs, in.Body.Status)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(batchResultOutputFrom(result)), nil
}

func (handler *Handler) AccountArchiveBatch(ctx context.Context, in *contract.BatchAccountInput) (*contract.JsonOutput[contract.BatchResultOutput], error) {
	correlationID, _ := httpx.RequestIDFromContext(ctx)
	result, err := handler.service.BatchArchiveAccountsIdempotent(ctx, in.IdempotencyKey, correlationID, in.Body.AccountIDs)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(batchResultOutputFrom(result)), nil
}

func (handler *Handler) ResetPassword(ctx context.Context, in *contract.PasswordInput) (*contract.EmptyOutput, error) {
	if err := handler.service.ResetPassword(ctx, in.ID, in.Body.Password); err != nil {
		return nil, problem(ctx, err)
	}
	return &contract.EmptyOutput{}, nil
}

func (handler *Handler) AccountRolesRead(ctx context.Context, in *contract.IdInput) (*contract.JsonOutput[contract.AccountRolesResponse], error) {
	view, err := handler.service.AccountRolesSnapshot(ctx, in.ID)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(accountRolesOutput(view)), nil
}

func (handler *Handler) AccountRoles(ctx context.Context, in *contract.RoleIDsInput) (*contract.JsonOutput[contract.AssignmentResponse], error) {
	result, err := handler.service.ReplaceAccountRoles(ctx, in.ID, in.Body.ExpectedAccountVersion, in.Body.RoleIDs)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(assignmentOutput(in.ID, result)), nil
}

func (handler *Handler) Roles(ctx context.Context, in *contract.PageInput) (*contract.JsonOutput[contract.ListResponse[contract.RoleResponse]], error) {
	result, err := handler.service.ListRolesSorted(ctx, in.Offset, in.Limit, in.Query, in.Sort)
	if err != nil {
		return nil, problem(ctx, err)
	}
	items := make([]contract.RoleResponse, len(result.Items))
	for i, item := range result.Items {
		items[i] = roleOutput(item)
	}
	return jsonEnvelope(contract.ListResponse[contract.RoleResponse]{Items: items, Offset: result.Offset, Limit: result.Limit, Total: result.Total}), nil
}

func (handler *Handler) RoleRead(ctx context.Context, in *contract.IdInput) (*contract.JsonOutput[contract.RoleDetailResponse], error) {
	result, err := handler.service.RoleDetail(ctx, in.ID)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(roleDetailOutput(result)), nil
}

func (handler *Handler) CreateRole(ctx context.Context, in *contract.CreateRoleInput) (*contract.JsonOutput[contract.RoleResponse], error) {
	item, err := handler.service.CreateRole(ctx, in.Body.Code, in.Body.Name, in.Body.Description)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(roleOutput(item)), nil
}

func (handler *Handler) RoleUpdate(ctx context.Context, in *contract.UpdateRoleInput) (*contract.JsonOutput[contract.RoleResponse], error) {
	item, err := handler.service.UpdateRoleInfo(ctx, in.ID, in.Body.ExpectedRoleVersion, in.Body.Name, in.Body.Description)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(roleOutput(item)), nil
}

func (handler *Handler) RoleArchive(ctx context.Context, in *contract.ArchiveInput) (*contract.EmptyOutput, error) {
	if err := handler.service.ArchiveRole(ctx, in.ID); err != nil {
		return nil, problem(ctx, err)
	}
	return &contract.EmptyOutput{}, nil
}

func (handler *Handler) RolePermissionsRead(ctx context.Context, in *contract.IdInput) (*contract.JsonOutput[contract.RolePermissionsResponse], error) {
	view, err := handler.service.RolePermissionsSnapshot(ctx, in.ID)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(rolePermissionsOutput(view)), nil
}

func (handler *Handler) RolePermissions(ctx context.Context, in *contract.PermissionKeysInput) (*contract.JsonOutput[contract.AssignmentResponse], error) {
	result, err := handler.service.ReplaceRolePermissions(ctx, in.ID, in.Body.ExpectedRoleVersion, in.Body.PermissionKeys)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(assignmentOutput(in.ID, result)), nil
}

func (handler *Handler) Permissions(_ context.Context, _ *struct{}) (*contract.JsonOutput[[]contract.PermissionResponse], error) {
	definitions := handler.service.Permissions()
	items := make([]contract.PermissionResponse, len(definitions))
	for i, item := range definitions {
		items[i] = permissionOutput(item)
	}
	return jsonEnvelope(items), nil
}

func (handler *Handler) RoleAccountsRead(ctx context.Context, in *contract.RoleAccountsInput) (*contract.JsonOutput[contract.ListResponse[contract.AccountResponse]], error) {
	result, err := handler.service.ListAccountsForRole(ctx, in.ID, in.Offset, in.Limit)
	if err != nil {
		return nil, problem(ctx, err)
	}
	items := make([]contract.AccountResponse, len(result.Items))
	for index, item := range result.Items {
		items[index] = accountOutput(item)
	}
	return jsonEnvelope(contract.ListResponse[contract.AccountResponse]{Items: items, Offset: result.Offset, Limit: result.Limit, Total: result.Total}), nil
}

func (handler *Handler) PermissionRolesRead(ctx context.Context, in *contract.PermissionRolesInput) (*contract.JsonOutput[contract.ListResponse[contract.RoleResponse]], error) {
	result, err := handler.service.ListRolesForPermission(ctx, permissioncatalog.Key(in.Key), in.Offset, in.Limit)
	if err != nil {
		return nil, problem(ctx, err)
	}
	items := make([]contract.RoleResponse, len(result.Items))
	for index, item := range result.Items {
		items[index] = roleOutput(item)
	}
	return jsonEnvelope(contract.ListResponse[contract.RoleResponse]{Items: items, Offset: result.Offset, Limit: result.Limit, Total: result.Total}), nil
}

func (handler *Handler) ApiTokens(ctx context.Context, in *contract.ApiTokenListInput) (*contract.JsonOutput[contract.ListResponse[contract.ApiTokenResponse]], error) {
	_, current, ok := service.SessionFromContext(ctx)
	if !ok {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", nil))
	}
	result, err := handler.service.ListApiTokensSorted(ctx, current.Identity.AccountID, in.Offset, in.Limit, service.ApiTokenStatus(in.Status), in.Sort)
	if err != nil {
		return nil, problem(ctx, err)
	}
	items := make([]contract.ApiTokenResponse, len(result.Items))
	for index, item := range result.Items {
		items[index] = apiTokenViewOutput(item)
	}
	return jsonEnvelope(contract.ListResponse[contract.ApiTokenResponse]{Items: items, Offset: result.Offset, Limit: result.Limit, Total: result.Total}), nil
}

func (handler *Handler) ApiTokenCreate(ctx context.Context, in *contract.ApiTokenCreateInput) (*contract.JsonOutput[contract.ApiTokenIssuedResponse], error) {
	_, current, ok := service.SessionFromContext(ctx)
	if !ok {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", nil))
	}
	issued, err := handler.service.CreateApiToken(ctx, current.Identity.AccountID, in.Body.Name, in.Body.Description, in.Body.Scopes, in.Body.ExpiresAt)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(apiTokenIssuedOutput(issued)), nil
}

func (handler *Handler) ApiTokenUpdate(ctx context.Context, in *contract.ApiTokenUpdateInput) (*contract.EmptyOutput, error) {
	_, current, ok := service.SessionFromContext(ctx)
	if !ok {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", nil))
	}
	if err := handler.service.UpdateApiToken(ctx, current.Identity.AccountID, in.ID, in.Body.Name, in.Body.Description, in.Body.ExpiresAt, in.Body.NeverExpires); err != nil {
		return nil, problem(ctx, err)
	}
	return &contract.EmptyOutput{}, nil
}

func (handler *Handler) ApiTokenRotate(ctx context.Context, in *contract.ApiTokenPathInput) (*contract.JsonOutput[contract.ApiTokenIssuedResponse], error) {
	_, current, ok := service.SessionFromContext(ctx)
	if !ok {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", nil))
	}
	issued, err := handler.service.RotateApiToken(ctx, current.Identity.AccountID, in.ID)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(apiTokenIssuedOutput(issued)), nil
}

func (handler *Handler) ApiTokenDisable(ctx context.Context, in *contract.ApiTokenPathInput) (*contract.EmptyOutput, error) {
	_, current, ok := service.SessionFromContext(ctx)
	if !ok {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", nil))
	}
	if err := handler.service.DisableApiToken(ctx, current.Identity.AccountID, in.ID); err != nil {
		return nil, problem(ctx, err)
	}
	return &contract.EmptyOutput{}, nil
}

func (handler *Handler) ApiTokenEnable(ctx context.Context, in *contract.ApiTokenPathInput) (*contract.EmptyOutput, error) {
	_, current, ok := service.SessionFromContext(ctx)
	if !ok {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", nil))
	}
	if err := handler.service.EnableApiToken(ctx, current.Identity.AccountID, in.ID); err != nil {
		return nil, problem(ctx, err)
	}
	return &contract.EmptyOutput{}, nil
}

func (handler *Handler) ApiTokenRevoke(ctx context.Context, in *contract.ApiTokenPathInput) (*contract.EmptyOutput, error) {
	_, current, ok := service.SessionFromContext(ctx)
	if !ok {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", nil))
	}
	if err := handler.service.RevokeApiToken(ctx, current.Identity.AccountID, in.ID); err != nil {
		return nil, problem(ctx, err)
	}
	return &contract.EmptyOutput{}, nil
}

func (handler *Handler) ApiTokenRevokeBatch(ctx context.Context, in *contract.ApiTokenBatchRevokeInput) (*contract.JsonOutput[contract.BatchResultOutput], error) {
	_, current, ok := service.SessionFromContext(ctx)
	if !ok {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", nil))
	}
	correlationID, _ := httpx.RequestIDFromContext(ctx)
	result, err := handler.service.BatchRevokeApiTokensIdempotent(ctx, in.IdempotencyKey, correlationID, current.Identity.AccountID, in.Body.TokenIDs)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(batchResultOutputFrom(result)), nil
}

func (handler *Handler) MFABegin(ctx context.Context, _ *struct{}) (*contract.JsonOutput[contract.MfaEnrollResponse], error) {
	_, current, ok := service.SessionFromContext(ctx)
	if !ok {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", nil))
	}
	view, err := handler.service.BeginMFAEnroll(ctx, current.Identity.AccountID)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(contract.MfaEnrollResponse{Secret: view.Secret, URI: view.URI}), nil
}

func (handler *Handler) MFAStatus(ctx context.Context, _ *struct{}) (*contract.JsonOutput[contract.MfaStatusResponse], error) {
	_, current, ok := service.SessionFromContext(ctx)
	if !ok {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", nil))
	}
	registered, err := handler.service.MFABound(ctx, current.Identity.AccountID)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(contract.MfaStatusResponse{Registered: registered}), nil
}

func (handler *Handler) MFAConfirm(ctx context.Context, in *contract.MfaCodeInput) (*contract.JsonOutput[contract.MfaConfirmResponse], error) {
	_, current, ok := service.SessionFromContext(ctx)
	if !ok {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", nil))
	}
	codes, err := handler.service.ConfirmMFAEnroll(ctx, current.Identity.AccountID, in.Body.Code)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return jsonEnvelope(contract.MfaConfirmResponse{RecoveryCodes: codes}), nil
}

func (handler *Handler) MFADisable(ctx context.Context, in *contract.MfaCodeInput) (*contract.EmptyOutput, error) {
	_, current, ok := service.SessionFromContext(ctx)
	if !ok {
		return nil, httpx.NewProtocolProblemError(ctx, statusError(http.StatusUnauthorized, "unauthenticated", nil))
	}
	if err := handler.service.DisableMFA(ctx, current.Identity.AccountID, in.Body.Code); err != nil {
		return nil, problem(ctx, err)
	}
	return &contract.EmptyOutput{}, nil
}

func (handler *Handler) MFAVerify(ctx context.Context, in *contract.MfaVerifyInput) (*contract.SessionOutputEnvelope, error) {
	v, err := handler.service.VerifyMFAChallenge(ctx, in.Body.ChallengeID, in.Body.Code)
	if err != nil {
		return nil, problem(ctx, err)
	}
	return sessionEnvelope(v), nil
}
