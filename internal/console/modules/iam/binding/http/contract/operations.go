// Package contract 拥有 IAM 的 HTTP 操作、请求与响应声明。
package contract

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	iampermission "github.com/rin721/go-scaffold-template/internal/console/modules/iam/binding/permission"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
)

const (
	opSetup                = "iam.setup"
	opLogin                = "iam.login"
	opSession              = "iam.session.read"
	opLogout               = "iam.logout"
	opChangePassword       = "iam.self.password.change"
	opSelfProfileUpdate    = "iam.self.profile.update"
	opSelfPreferences      = "iam.self.preferences.read"
	opSelfPreferencesWrite = "iam.self.preferences.write"
	opSelfArchive          = "iam.self.archive"
	opSelfArchiveConfirm   = "iam.self.archive.confirm"
	opAccounts             = "iam.accounts.list"
	opAccountRead          = "iam.accounts.read"
	opCreateAccount        = "iam.accounts.create"
	opAccountStatus        = "iam.accounts.status"
	opAccountUpdate        = "iam.accounts.update"
	opAccountArchive       = "iam.accounts.archive"
	opAccountStatusBatch   = "iam.accounts.status.batch"
	opAccountArchiveBatch  = "iam.accounts.archive.batch"
	opResetPassword        = "iam.accounts.password.reset"
	opAccountRolesRead     = "iam.accounts.roles.read"
	opAccountRoles         = "iam.accounts.roles.replace"
	opRoles                = "iam.roles.list"
	opRoleRead             = "iam.roles.read"
	opCreateRole           = "iam.roles.create"
	opRoleUpdate           = "iam.roles.update"
	opRoleArchive          = "iam.roles.archive"
	opRolePermissionsRead  = "iam.roles.permissions.read"
	opRolePermissions      = "iam.roles.permissions.replace"
	opRoleAccountsRead     = "iam.roles.accounts.list"
	opPermissions          = "iam.permissions.list"
	opPermissionRolesRead  = "iam.permissions.roles.list"
	opSessionList          = "iam.sessions.list"
	opSessionRevoke        = "iam.sessions.revoke"
	opApiTokens            = "iam.api-tokens.list"
	opApiTokenCreate       = "iam.api-tokens.create"
	opApiTokenUpdate       = "iam.api-tokens.update"
	opApiTokenRotate       = "iam.api-tokens.rotate"
	opApiTokenDisable      = "iam.api-tokens.disable"
	opApiTokenEnable       = "iam.api-tokens.enable"
	opApiTokenRevoke       = "iam.api-tokens.revoke"
	opApiTokenRevokeBatch  = "iam.api-tokens.revoke.batch"
	opMFABegin             = "iam.self.mfa.begin"
	opMFAStatus            = "iam.self.mfa.status"
	opMFAConfirm           = "iam.self.mfa.confirm"
	opMFADisable           = "iam.self.mfa.disable"
	opMFAVerify            = "iam.login.mfa-verify"
)

func definition(id, method, path, security, policy, scope, action string) huma.Operation {
	return humabinding.JSONDefinition(huma.Operation{OperationID: id, Method: method, Path: path, Tags: []string{"IAM"}}, humabinding.Definition{ID: id, Method: method, Path: path, Security: security, Policy: policy, Scope: scope, Action: action})
}
func protected(id, method, path, scope string) huma.Operation {
	return definition(id, method, path, humabinding.SecurityWebUISession, humabinding.PolicyProtected, scope, id)
}
func public(id, method, path string) huma.Operation {
	return definition(id, method, path, humabinding.SecurityNone, humabinding.PolicyPublic, "", "")
}

// Operations 由当代 IAM HTTP 处理器实现，方法签名同时约束文档与真实路由。
type Operations interface {
	RequireOrigin(huma.Context, func(huma.Context))
	RequireMutation(huma.Context, func(huma.Context))
	Setup(context.Context, *SetupInput) (*SessionOutputEnvelope, error)
	Login(context.Context, *LoginInput) (*LoginResultEnvelope, error)
	Session(context.Context, *struct{}) (*SessionOutputEnvelope, error)
	Logout(context.Context, *OriginInput) (*LogoutOutput, error)
	ChangePassword(context.Context, *ChangePasswordInput) (*EmptyOutput, error)
	SelfProfileUpdate(context.Context, *UpdateSelfProfileInput) (*JsonOutput[ProfileResponse], error)
	SelfPreferences(context.Context, *struct{}) (*JsonOutput[PreferencesResponse], error)
	SelfPreferencesWrite(context.Context, *UpdatePreferencesInput) (*JsonOutput[PreferencesResponse], error)
	SelfArchive(context.Context, *SelfArchiveInput) (*SelfArchiveBeginOutput, error)
	SelfArchiveConfirm(context.Context, *SelfArchiveInput) (*EmptyOutput, error)
	SessionList(context.Context, *SessionListInput) (*JsonOutput[ListResponse[SessionInfoResponse]], error)
	SessionRevoke(context.Context, *SessionRevokeInput) (*EmptyOutput, error)
	Accounts(context.Context, *AccountsListInput) (*JsonOutput[ListResponse[AccountResponse]], error)
	AccountRead(context.Context, *IdInput) (*JsonOutput[AccountDetailResponse], error)
	CreateAccount(context.Context, *CreateAccountInput) (*JsonOutput[AccountResponse], error)
	AccountStatus(context.Context, *StatusInput) (*EmptyOutput, error)
	AccountUpdate(context.Context, *UpdateAccountInput) (*EmptyOutput, error)
	AccountArchive(context.Context, *ArchiveInput) (*EmptyOutput, error)
	AccountStatusBatch(context.Context, *BatchAccountInput) (*JsonOutput[BatchResultOutput], error)
	AccountArchiveBatch(context.Context, *BatchAccountInput) (*JsonOutput[BatchResultOutput], error)
	ResetPassword(context.Context, *PasswordInput) (*EmptyOutput, error)
	AccountRolesRead(context.Context, *IdInput) (*JsonOutput[AccountRolesResponse], error)
	AccountRoles(context.Context, *RoleIDsInput) (*JsonOutput[AssignmentResponse], error)
	Roles(context.Context, *PageInput) (*JsonOutput[ListResponse[RoleResponse]], error)
	RoleRead(context.Context, *IdInput) (*JsonOutput[RoleDetailResponse], error)
	CreateRole(context.Context, *CreateRoleInput) (*JsonOutput[RoleResponse], error)
	RoleUpdate(context.Context, *UpdateRoleInput) (*JsonOutput[RoleResponse], error)
	RoleArchive(context.Context, *ArchiveInput) (*EmptyOutput, error)
	RolePermissionsRead(context.Context, *IdInput) (*JsonOutput[RolePermissionsResponse], error)
	RolePermissions(context.Context, *PermissionKeysInput) (*JsonOutput[AssignmentResponse], error)
	Permissions(context.Context, *struct{}) (*JsonOutput[[]PermissionResponse], error)
	RoleAccountsRead(context.Context, *RoleAccountsInput) (*JsonOutput[ListResponse[AccountResponse]], error)
	PermissionRolesRead(context.Context, *PermissionRolesInput) (*JsonOutput[ListResponse[RoleResponse]], error)
	ApiTokens(context.Context, *ApiTokenListInput) (*JsonOutput[ListResponse[ApiTokenResponse]], error)
	ApiTokenCreate(context.Context, *ApiTokenCreateInput) (*JsonOutput[ApiTokenIssuedResponse], error)
	ApiTokenUpdate(context.Context, *ApiTokenUpdateInput) (*EmptyOutput, error)
	ApiTokenRotate(context.Context, *ApiTokenPathInput) (*JsonOutput[ApiTokenIssuedResponse], error)
	ApiTokenDisable(context.Context, *ApiTokenPathInput) (*EmptyOutput, error)
	ApiTokenEnable(context.Context, *ApiTokenPathInput) (*EmptyOutput, error)
	ApiTokenRevoke(context.Context, *ApiTokenPathInput) (*EmptyOutput, error)
	ApiTokenRevokeBatch(context.Context, *ApiTokenBatchRevokeInput) (*JsonOutput[BatchResultOutput], error)
	MFABegin(context.Context, *struct{}) (*JsonOutput[MfaEnrollResponse], error)
	MFAStatus(context.Context, *struct{}) (*JsonOutput[MfaStatusResponse], error)
	MFAConfirm(context.Context, *MfaCodeInput) (*JsonOutput[MfaConfirmResponse], error)
	MFADisable(context.Context, *MfaCodeInput) (*EmptyOutput, error)
	MFAVerify(context.Context, *MfaVerifyInput) (*SessionOutputEnvelope, error)
}

// Registration 提供离线文档使用的类型化操作。
func Registration() humabinding.Registration {
	return func(api huma.API) { Register(api, nil) }
}

// Register 使用同一声明绑定当代处理器与操作级中间件。
func Register(api huma.API, handlers Operations) {
	var origin, mutation huma.Middlewares
	if handlers != nil {
		origin = huma.Middlewares{handlers.RequireOrigin}
		mutation = huma.Middlewares{handlers.RequireMutation}
	}
	setup := public(opSetup, http.MethodPost, "/api/v1/iam/setup")
	setup.DefaultStatus = http.StatusCreated
	setup.Middlewares = origin
	bind(api, setup, handlers, Operations.Setup)
	login := public(opLogin, http.MethodPost, "/api/v1/iam/login")
	login.Middlewares = origin
	bind(api, login, handlers, Operations.Login)
	bind(api, protected(opSession, http.MethodGet, "/api/v1/iam/session", string(iampermission.SelfRead)), handlers, Operations.Session)
	logout := protected(opLogout, http.MethodPost, "/api/v1/iam/logout", string(iampermission.SelfRead))
	logout.DefaultStatus = http.StatusNoContent
	logout.Middlewares = mutation
	bind(api, logout, handlers, Operations.Logout)
	change := protected(opChangePassword, http.MethodPost, "/api/v1/iam/self/password", string(iampermission.SelfPasswordWrite))
	change.DefaultStatus = http.StatusNoContent
	change.Middlewares = mutation
	bind(api, change, handlers, Operations.ChangePassword)

	// 072：自服务主页资料更新：昵称/介绍/出生日期（乐观锁），不撤销会话。
	selfProfile := protected(opSelfProfileUpdate, http.MethodPatch, "/api/v1/iam/self/profile", string(iampermission.SelfProfileWrite))
	selfProfile.Middlewares = mutation
	bind(api, selfProfile, handlers, Operations.SelfProfileUpdate)

	// 090 BE-090-005：跨设备用户偏好（自服务）：读取有效偏好（默认+覆盖）与
	// PATCH 合并更新；写操作要求 CSRF。偏好不撤销会话、不触发安全告警。
	selfPreferences := protected(opSelfPreferences, http.MethodGet, "/api/v1/iam/self/preferences", string(iampermission.SelfPreferencesRead))
	bind(api, selfPreferences, handlers, Operations.SelfPreferences)
	selfPreferencesWrite := protected(opSelfPreferencesWrite, http.MethodPatch, "/api/v1/iam/self/preferences", string(iampermission.SelfPreferencesWrite))
	selfPreferencesWrite.Middlewares = mutation
	bind(api, selfPreferencesWrite, handlers, Operations.SelfPreferencesWrite)

	// 072：自服务软注销（两步确认）：首调生成 confirmationId，二次确认归档并吊销会话。
	selfArchiveBegin := protected(opSelfArchive, http.MethodPost, "/api/v1/iam/self/archive", string(iampermission.SelfArchive))
	selfArchiveBegin.Middlewares = mutation
	bind(api, selfArchiveBegin, handlers, Operations.SelfArchive)
	selfArchiveConfirm := protected(opSelfArchiveConfirm, http.MethodPost, "/api/v1/iam/self/archive/confirm", string(iampermission.SelfArchive))
	selfArchiveConfirm.DefaultStatus = http.StatusNoContent
	selfArchiveConfirm.Middlewares = mutation
	bind(api, selfArchiveConfirm, handlers, Operations.SelfArchiveConfirm)

	// 会话集中管理：列表（自助/管理员按账号，支持分页与 active/revoked/all 过滤）
	// 与批量吊销。列表返回摘要视图（IDHash hex），不泄露明文 SessionID。
	bind(api, protected(opSessionList, http.MethodGet, "/api/v1/iam/sessions", string(iampermission.SelfRead)), handlers, Operations.SessionList)
	revoke := protected(opSessionRevoke, http.MethodPost, "/api/v1/iam/sessions/revoke", string(iampermission.AccountWrite))
	revoke.DefaultStatus = http.StatusNoContent
	revoke.Middlewares = mutation
	bind(api, revoke, handlers, Operations.SessionRevoke)

	bind(api, protected(opAccounts, http.MethodGet, "/api/v1/iam/accounts", string(iampermission.AccountRead)), handlers, Operations.Accounts)
	bind(api, protected(opAccountRead, http.MethodGet, "/api/v1/iam/accounts/{id}", string(iampermission.AccountRead)), handlers, Operations.AccountRead)
	createAccount := protected(opCreateAccount, http.MethodPost, "/api/v1/iam/accounts", string(iampermission.AccountWrite))
	createAccount.DefaultStatus = http.StatusCreated
	createAccount.Middlewares = mutation
	bind(api, createAccount, handlers, Operations.CreateAccount)
	bindMutation(api, protected(opAccountStatus, http.MethodPatch, "/api/v1/iam/accounts/{id}/status", string(iampermission.AccountWrite)), handlers, Operations.AccountStatus)
	bindMutation(api, protected(opAccountUpdate, http.MethodPatch, "/api/v1/iam/accounts/{id}", string(iampermission.AccountWrite)), handlers, Operations.AccountUpdate)
	bindMutation(api, protected(opAccountArchive, http.MethodPost, "/api/v1/iam/accounts/{id}/archive", string(iampermission.AccountWrite)), handlers, Operations.AccountArchive)
	// 批量启停/批量归档：逐账号复用既有安全语义（owner 不变量/安全 revision/
	// session 撤销/审计），失败不中止，返回成功与失败计数（084 产品化补全）。
	batchStatus := protected(opAccountStatusBatch, http.MethodPost, "/api/v1/iam/accounts/batch-status", string(iampermission.AccountWrite))
	batchStatus.Middlewares = mutation
	bind(api, batchStatus, handlers, Operations.AccountStatusBatch)
	batchArchive := protected(opAccountArchiveBatch, http.MethodPost, "/api/v1/iam/accounts/batch-archive", string(iampermission.AccountWrite))
	batchArchive.Middlewares = mutation
	bind(api, batchArchive, handlers, Operations.AccountArchiveBatch)
	bindMutation(api, protected(opResetPassword, http.MethodPost, "/api/v1/iam/accounts/{id}/password-reset", string(iampermission.AccountWrite)), handlers, Operations.ResetPassword)
	bind(api, protected(opAccountRolesRead, http.MethodGet, "/api/v1/iam/accounts/{id}/roles", string(iampermission.AccountRead)), handlers, Operations.AccountRolesRead)
	accountRolesReplace := protected(opAccountRoles, http.MethodPut, "/api/v1/iam/accounts/{id}/roles", string(iampermission.AccountWrite))
	accountRolesReplace.Middlewares = mutation
	bind(api, accountRolesReplace, handlers, Operations.AccountRoles)

	bind(api, protected(opRoles, http.MethodGet, "/api/v1/iam/roles", string(iampermission.RoleRead)), handlers, Operations.Roles)
	bind(api, protected(opRoleRead, http.MethodGet, "/api/v1/iam/roles/{id}", string(iampermission.RoleRead)), handlers, Operations.RoleRead)
	createRole := protected(opCreateRole, http.MethodPost, "/api/v1/iam/roles", string(iampermission.RoleWrite))
	createRole.DefaultStatus = http.StatusCreated
	createRole.Middlewares = mutation
	bind(api, createRole, handlers, Operations.CreateRole)
	roleUpdate := protected(opRoleUpdate, http.MethodPatch, "/api/v1/iam/roles/{id}", string(iampermission.RoleWrite))
	roleUpdate.Middlewares = mutation
	bind(api, roleUpdate, handlers, Operations.RoleUpdate)
	bindMutation(api, protected(opRoleArchive, http.MethodPost, "/api/v1/iam/roles/{id}/archive", string(iampermission.RoleWrite)), handlers, Operations.RoleArchive)
	bind(api, protected(opRolePermissionsRead, http.MethodGet, "/api/v1/iam/roles/{id}/permissions", string(iampermission.RoleRead)), handlers, Operations.RolePermissionsRead)
	permissionsReplace := protected(opRolePermissions, http.MethodPut, "/api/v1/iam/roles/{id}/permissions", string(iampermission.RoleWrite))
	permissionsReplace.Middlewares = mutation
	bind(api, permissionsReplace, handlers, Operations.RolePermissions)
	bind(api, protected(opPermissions, http.MethodGet, "/api/v1/iam/permissions", string(iampermission.PermissionRead)), handlers, Operations.Permissions)
	// 反向影响分析（076）：角色→持有账号、权限键→使用角色；只读、分页，
	// 权限复用既有 role:read / permission:read，不新增权限键。
	bind(api, protected(opRoleAccountsRead, http.MethodGet, "/api/v1/iam/roles/{id}/accounts", string(iampermission.RoleRead)), handlers, Operations.RoleAccountsRead)
	bind(api, protected(opPermissionRolesRead, http.MethodGet, "/api/v1/iam/permissions/roles", string(iampermission.PermissionRead)), handlers, Operations.PermissionRolesRead)

	// API-Token（078/080，R078-001/R080-001）：机器访问凭据；secret 明文只在
	// 创建/轮换响应一次；列表支持 status 过滤；PATCH 元数据与 disable/enable。
	bind(api, protected(opApiTokens, http.MethodGet, "/api/v1/iam/api-tokens", string(iampermission.ApiTokenRead)), handlers, Operations.ApiTokens)
	createApiToken := protected(opApiTokenCreate, http.MethodPost, "/api/v1/iam/api-tokens", string(iampermission.ApiTokenWrite))
	createApiToken.Middlewares = mutation
	bind(api, createApiToken, handlers, Operations.ApiTokenCreate)
	updateApiToken := protected(opApiTokenUpdate, http.MethodPatch, "/api/v1/iam/api-tokens/{id}", string(iampermission.ApiTokenWrite))
	updateApiToken.Middlewares = mutation
	bind(api, updateApiToken, handlers, Operations.ApiTokenUpdate)
	rotateApiToken := protected(opApiTokenRotate, http.MethodPost, "/api/v1/iam/api-tokens/{id}/rotate", string(iampermission.ApiTokenWrite))
	rotateApiToken.Middlewares = mutation
	bind(api, rotateApiToken, handlers, Operations.ApiTokenRotate)
	disableApiToken := protected(opApiTokenDisable, http.MethodPost, "/api/v1/iam/api-tokens/{id}/disable", string(iampermission.ApiTokenWrite))
	disableApiToken.Middlewares = mutation
	bind(api, disableApiToken, handlers, Operations.ApiTokenDisable)
	enableApiToken := protected(opApiTokenEnable, http.MethodPost, "/api/v1/iam/api-tokens/{id}/enable", string(iampermission.ApiTokenWrite))
	enableApiToken.Middlewares = mutation
	bind(api, enableApiToken, handlers, Operations.ApiTokenEnable)
	revokeApiToken := protected(opApiTokenRevoke, http.MethodPost, "/api/v1/iam/api-tokens/{id}/revoke", string(iampermission.ApiTokenWrite))
	revokeApiToken.Middlewares = mutation
	bind(api, revokeApiToken, handlers, Operations.ApiTokenRevoke)
	// 批量吊销令牌（090 PAGE-090-002）：Idempotency-Key 稳定重放，逐项失败不中止。
	revokeBatch := protected(opApiTokenRevokeBatch, http.MethodPost, "/api/v1/iam/api-tokens/batch-revoke", string(iampermission.ApiTokenWrite))
	revokeBatch.Middlewares = mutation
	bind(api, revokeBatch, handlers, Operations.ApiTokenRevokeBatch)

	// MFA/TOTP（078，R078-002）：自助绑定/确认/解绑 + 登录第二步验证。
	mfaBegin := protected(opMFABegin, http.MethodPost, "/api/v1/iam/self/mfa", string(iampermission.SelfPasswordWrite))
	mfaBegin.Middlewares = mutation
	bind(api, mfaBegin, handlers, Operations.MFABegin)
	bind(api, protected(opMFAStatus, http.MethodGet, "/api/v1/iam/self/mfa", string(iampermission.SelfRead)), handlers, Operations.MFAStatus)
	mfaConfirm := protected(opMFAConfirm, http.MethodPost, "/api/v1/iam/self/mfa/confirm", string(iampermission.SelfPasswordWrite))
	mfaConfirm.Middlewares = mutation
	bind(api, mfaConfirm, handlers, Operations.MFAConfirm)
	mfaDisable := protected(opMFADisable, http.MethodPost, "/api/v1/iam/self/mfa/disable", string(iampermission.SelfPasswordWrite))
	mfaDisable.Middlewares = mutation
	bind(api, mfaDisable, handlers, Operations.MFADisable)
	mfaVerify := public(opMFAVerify, http.MethodPost, "/api/v1/iam/login/mfa-verify")
	mfaVerify.Middlewares = origin
	bind(api, mfaVerify, handlers, Operations.MFAVerify)
}

func bind[I, O any](api huma.API, op huma.Operation, handlers Operations, call func(Operations, context.Context, *I) (*O, error)) {
	huma.Register(api, op, func(ctx context.Context, input *I) (*O, error) {
		if handlers == nil {
			return nil, huma.Error503ServiceUnavailable("IAM handler unavailable")
		}
		return call(handlers, ctx, input)
	})
}

func bindMutation[I any](api huma.API, op huma.Operation, handlers Operations, call func(Operations, context.Context, *I) (*EmptyOutput, error)) {
	op.DefaultStatus = http.StatusNoContent
	if handlers != nil {
		op.Middlewares = huma.Middlewares{handlers.RequireMutation}
	}
	bind(api, op, handlers, call)
}
