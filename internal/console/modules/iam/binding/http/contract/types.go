package contract

import (
	"time"

	"github.com/rin721/go-scaffold-template/internal/console/modules/iam/model"
	permissioncatalog "github.com/rin721/go-scaffold-template/internal/permission"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
)

type OriginInput struct {
	Origin string `header:"Origin" required:"true"`
}

type LoginInput struct {
	Origin string `header:"Origin" required:"true"`
	Body   struct {
		Username string `json:"username" minLength:"3" maxLength:"64"`
		Password string `json:"password" minLength:"1" maxLength:"128"`
	}
}

type SetupInput struct {
	Origin string `header:"Origin" required:"true"`
	Body   struct {
		SetupToken  string `json:"setupToken" minLength:"1" maxLength:"512"`
		Username    string `json:"username" minLength:"3" maxLength:"64"`
		DisplayName string `json:"displayName" minLength:"1" maxLength:"128"`
		Password    string `json:"password" minLength:"1" maxLength:"128"`
	}
}

type PageInput struct {
	Offset int    `query:"offset" minimum:"0" default:"0"`
	Limit  int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	Query  string `query:"query" maxLength:"128"`
	Sort   string `query:"sort" maxLength:"32"`
}

type AccountsListInput struct {
	Offset   int                          `query:"offset" minimum:"0" default:"0"`
	Limit    int                          `query:"limit" minimum:"1" maximum:"100" default:"20"`
	Query    string                       `query:"query" maxLength:"128"`
	Status   humabinding.Optional[string] `query:"status" enum:"active,disabled"`
	Archived humabinding.Optional[bool]   `query:"archived"`
	RoleID   string                       `query:"roleId" maxLength:"36"`
	Sort     string                       `query:"sort" maxLength:"32"`
}

type RoleAccountsInput struct {
	ID     string `path:"id"`
	Offset int    `query:"offset" minimum:"0" default:"0"`
	Limit  int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
}

type PermissionRolesInput struct {
	Key    string `query:"key" minLength:"1" maxLength:"128"`
	Offset int    `query:"offset" minimum:"0" default:"0"`
	Limit  int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
}

type IdInput struct {
	ID string `path:"id"`
}

type CreateAccountInput struct {
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		Username    string `json:"username" minLength:"3" maxLength:"64"`
		DisplayName string `json:"displayName" minLength:"1" maxLength:"128"`
		Password    string `json:"password" minLength:"1" maxLength:"128"`
	}
}

type StatusInput struct {
	ID        string `path:"id"`
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		Status model.AccountStatus `json:"status" enum:"active,disabled"`
	}
}

type UpdateAccountInput struct {
	ID        string `path:"id"`
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		ExpectedAccountVersion uint64 `json:"expectedAccountVersion"`
		DisplayName            string `json:"displayName" minLength:"1" maxLength:"128"`
	}
}

type ArchiveInput struct {
	ID        string `path:"id"`
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
}

type PasswordInput struct {
	ID        string `path:"id"`
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		Password string `json:"password" minLength:"1" maxLength:"128"`
	}
}

// BatchAccountInput 是批量账号操作的请求（状态/归档共用）：
// 扁平声明 Header 与 Body，避免 embedded struct 的 path 绑定不可靠问题。
type BatchAccountInput struct {
	Origin         string `header:"Origin" required:"true"`
	CSRFToken      string `header:"X-CSRF-Token" required:"true"`
	IdempotencyKey string `header:"Idempotency-Key" required:"true" minLength:"1" maxLength:"128"`
	Body           struct {
		AccountIDs []string            `json:"accountIds" minItems:"1" maxItems:"100"`
		Status     model.AccountStatus `json:"status" enum:"active,disabled"`
	}
}

// BatchResultOutput 返回请求、处理、成功和失败的完整集合，并用 correlationId
// 关联同一次管理操作产生的审计与诊断。
type BatchResultOutput struct {
	RequestedCount int                      `json:"requestedCount"`
	ProcessedCount int                      `json:"processedCount"`
	Succeeded      []model.BatchItemSuccess `json:"succeeded"`
	Failed         []model.BatchItemFailure `json:"failed"`
	CorrelationID  string                   `json:"correlationId,omitempty"`
}

// RoleIDsInput 扁平声明路径/Header 与 body，避免 embedded struct 的 path
// 参数绑定歧义；huma 只直接绑定本结构体字段。
type RoleIDsInput struct {
	ID        string `path:"id"`
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		ExpectedAccountVersion uint64   `json:"expectedAccountVersion"`
		RoleIDs                []string `json:"roleIds"`
	}
}

type PermissionKeysInput struct {
	ID        string `path:"id"`
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		ExpectedRoleVersion uint64                  `json:"expectedRoleVersion"`
		PermissionKeys      []permissioncatalog.Key `json:"permissionKeys"`
	}
}

type ChangePasswordInput struct {
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		CurrentPassword string `json:"currentPassword" minLength:"1" maxLength:"128"`
		NewPassword     string `json:"newPassword" minLength:"1" maxLength:"128"`
	}
}

type UpdateSelfProfileInput struct {
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		ExpectedVersion uint64 `json:"expectedVersion"`
		Nickname        string `json:"nickname" maxLength:"64"`
		Bio             string `json:"bio" maxLength:"2048"`
		BirthDate       string `json:"birthDate" maxLength:"16"`
	}
}

// UpdatePreferencesInput 是偏好更新的 HTTP 输入：字段省略表示保持现值
// （PATCH 语义）；显式枚举/布尔字段必须合法，非法值返回 400。
type UpdatePreferencesInput struct {
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		Language      string `json:"language,omitempty" enum:"zh-CN,en-US"`
		TimeZone      string `json:"timeZone,omitempty" maxLength:"64"`
		ThemeMode     string `json:"themeMode,omitempty" enum:"system,light,dark"`
		ThemePreset   string `json:"themePreset,omitempty" enum:"blue,cyan,green,violet,orange"`
		Density       string `json:"density,omitempty" enum:"comfortable,compact"`
		ReduceMotion  *bool  `json:"reduceMotion,omitempty"`
		Notifications *struct {
			EmailDigest   *bool `json:"emailDigest,omitempty"`
			InApp         *bool `json:"inApp,omitempty"`
			ShowSummaries *bool `json:"showSummaries,omitempty"`
			DailySummary  *bool `json:"dailySummary,omitempty"`
		} `json:"notifications,omitempty"`
	}
}

type SelfArchiveInput struct {
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		ConfirmationID string `json:"confirmationId"`
	}
}

type SelfArchiveBeginOutput struct {
	ConfirmationID string `json:"confirmationId"`
}

type CreateRoleInput struct {
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		Code        string `json:"code" minLength:"2" maxLength:"64"`
		Name        string `json:"name" minLength:"1" maxLength:"128"`
		Description string `json:"description" maxLength:"1024"`
	}
}

type UpdateRoleInput struct {
	ID        string `path:"id"`
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		ExpectedRoleVersion uint64 `json:"expectedRoleVersion"`
		Name                string `json:"name" minLength:"1" maxLength:"128"`
		Description         string `json:"description" maxLength:"1024"`
	}
}

type SessionOutputEnvelope struct {
	SetCookie    string `header:"Set-Cookie"`
	CacheControl string `header:"Cache-Control"`
	Body         SessionResponse
}

// LoginResultBody 平铺会话字段（与 SessionResponse 顶层同构，兼容既有登录
// 客户端读取 csrfToken/identity）；MFA 需要时只输出 mfaRequired/challengeId。
type LoginResultBody struct {
	Identity          IdentityResponse `json:"identity,omitempty"`
	CSRFToken         string           `json:"csrfToken,omitempty"`
	CreatedAt         time.Time        `json:"createdAt,omitempty"`
	IdleExpiresAt     time.Time        `json:"idleExpiresAt,omitempty"`
	AbsoluteExpiresAt time.Time        `json:"absoluteExpiresAt,omitempty"`
	MFARequired       bool             `json:"mfaRequired,omitempty"`
	ChallengeID       string           `json:"challengeId,omitempty"`
}

type LoginResultEnvelope struct {
	SetCookie    string `header:"Set-Cookie"`
	CacheControl string `header:"Cache-Control"`
	Body         LoginResultBody
}

type EmptyOutput struct{}

type LogoutOutput struct {
	SetCookie string `header:"Set-Cookie"`
}

type JsonOutput[T any] struct {
	CacheControl string `header:"Cache-Control"`
	Body         T
}

type IdentityResponse struct {
	AccountID          string                  `json:"accountId"`
	Username           string                  `json:"username"`
	DisplayName        string                  `json:"displayName"`
	Nickname           string                  `json:"nickname"`
	Bio                string                  `json:"bio"`
	BirthDate          string                  `json:"birthDate"`
	Permissions        []permissioncatalog.Key `json:"permissions"`
	MustChangePassword bool                    `json:"mustChangePassword"`
	SecurityRevision   uint64                  `json:"securityRevision"`
}

type SessionResponse struct {
	Identity          IdentityResponse `json:"identity"`
	CSRFToken         string           `json:"csrfToken,omitempty"`
	CreatedAt         time.Time        `json:"createdAt,omitempty"`
	IdleExpiresAt     time.Time        `json:"idleExpiresAt,omitempty"`
	AbsoluteExpiresAt time.Time        `json:"absoluteExpiresAt,omitempty"`
}

// PreferencesResponse 是跨设备用户偏好的 HTTP 投影（BE-090-005）：返回
// 默认值合并用户覆盖后的有效值；source 保留字段供后续组织策略覆盖扩展。
type PreferencesResponse struct {
	Language      string                           `json:"language"`
	TimeZone      string                           `json:"timeZone,omitempty"`
	ThemeMode     string                           `json:"themeMode" enum:"system,light,dark"`
	ThemePreset   string                           `json:"themePreset" enum:"blue,cyan,green,violet,orange"`
	Density       string                           `json:"density" enum:"comfortable,compact"`
	ReduceMotion  bool                             `json:"reduceMotion"`
	Notifications PreferencesNotificationsResponse `json:"notifications"`
}

type PreferencesNotificationsResponse struct {
	EmailDigest   bool `json:"emailDigest"`
	InApp         bool `json:"inApp"`
	ShowSummaries bool `json:"showSummaries"`
	DailySummary  bool `json:"dailySummary"`
}

type AccountResponse struct {
	ID                 string              `json:"id"`
	Username           string              `json:"username"`
	DisplayName        string              `json:"displayName"`
	Nickname           string              `json:"nickname"`
	Bio                string              `json:"bio"`
	BirthDate          string              `json:"birthDate"`
	Status             model.AccountStatus `json:"status" enum:"active,disabled"`
	Archived           bool                `json:"archived"`
	MustChangePassword bool                `json:"mustChangePassword"`
	SecurityRevision   uint64              `json:"securityRevision"`
	Version            uint64              `json:"version"`
}

type AccountDetailResponse struct {
	Account               AccountResponse `json:"account"`
	Roles                 []RoleResponse  `json:"roles"`
	AuthorizationRevision uint64          `json:"authorizationRevision"`
	ActiveSessionCount    int64           `json:"activeSessionCount"`
	TotalSessionCount     int64           `json:"totalSessionCount"`
	ActiveAPITokenCount   int64           `json:"activeApiTokenCount"`
	CreatedAt             time.Time       `json:"createdAt"`
	UpdatedAt             time.Time       `json:"updatedAt"`
}

type ProfileResponse struct {
	Username  string `json:"username"`
	Nickname  string `json:"nickname"`
	Bio       string `json:"bio"`
	BirthDate string `json:"birthDate"`
	Version   uint64 `json:"version"`
}

type RoleResponse struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Active      bool   `json:"active"`
	Archived    bool   `json:"archived"`
	System      bool   `json:"system"`
	Version     uint64 `json:"version"`
}

type PermissionResponse struct {
	Key                  string                 `json:"key"`
	OwnerModuleID        string                 `json:"ownerModuleId"`
	DescriptionMessageID string                 `json:"descriptionMessageId"`
	Risk                 permissioncatalog.Risk `json:"risk" enum:"standard,elevated,critical"`
}

type RoleDetailResponse struct {
	Role                    RoleResponse         `json:"role"`
	Permissions             []PermissionResponse `json:"permissions"`
	AuthorizationRevision   uint64               `json:"authorizationRevision"`
	AssignedAccountCount    int64                `json:"assignedAccountCount"`
	OwnerModuleCount        int                  `json:"ownerModuleCount"`
	ElevatedPermissionCount int                  `json:"elevatedPermissionCount"`
	CriticalPermissionCount int                  `json:"criticalPermissionCount"`
	CreatedAt               time.Time            `json:"createdAt"`
	UpdatedAt               time.Time            `json:"updatedAt"`
}

type AccountRolesResponse struct {
	AccountID             string   `json:"accountId"`
	AccountVersion        uint64   `json:"accountVersion"`
	AuthorizationRevision uint64   `json:"authorizationRevision"`
	RoleIDs               []string `json:"roleIds"`
}

type RolePermissionsResponse struct {
	RoleID                string                  `json:"roleId"`
	RoleVersion           uint64                  `json:"roleVersion"`
	AuthorizationRevision uint64                  `json:"authorizationRevision"`
	PermissionKeys        []permissioncatalog.Key `json:"permissionKeys"`
}

type AssignmentResponse struct {
	EntityID              string `json:"entityId"`
	EntityVersion         uint64 `json:"entityVersion"`
	AuthorizationRevision uint64 `json:"authorizationRevision"`
	Added                 int    `json:"added"`
	Removed               int    `json:"removed"`
}

type ListResponse[T any] struct {
	Items  []T   `json:"items"`
	Offset int   `json:"offset"`
	Limit  int   `json:"limit"`
	Total  int64 `json:"total"`
}

// SessionInfoResponse 是会话集中管理的元数据视图；只暴露摘要 IDHash（hex）
// 与过期信息，绝不泄露明文 SessionID 或 CSRF。
type SessionInfoResponse struct {
	IDHash            string     `json:"idHash"`
	AccountID         string     `json:"accountId"`
	CreatedAt         time.Time  `json:"createdAt"`
	LastSeenAt        time.Time  `json:"lastSeenAt"`
	IdleExpiresAt     time.Time  `json:"idleExpiresAt"`
	AbsoluteExpiresAt time.Time  `json:"absoluteExpiresAt"`
	RevokedAt         *time.Time `json:"revokedAt,omitempty"`
}

// API-Token（078/080）：管理视图不携带明文；Issued 响应只在创建/轮换时含 secret。
type ApiTokenResponse struct {
	ID          string                  `json:"id"`
	Name        string                  `json:"name"`
	Description string                  `json:"description,omitempty"`
	Scopes      []permissioncatalog.Key `json:"scopes"`
	ExpiresAt   *time.Time              `json:"expiresAt,omitempty"`
	RevokedAt   *time.Time              `json:"revokedAt,omitempty"`
	DisabledAt  *time.Time              `json:"disabledAt,omitempty"`
	CreatedAt   time.Time               `json:"createdAt"`
	LastUsed    *time.Time              `json:"lastUsedAt,omitempty"`
	Status      string                  `json:"status"`
}

type ApiTokenIssuedResponse struct {
	ID          string                  `json:"id"`
	Name        string                  `json:"name"`
	Description string                  `json:"description,omitempty"`
	Scopes      []permissioncatalog.Key `json:"scopes"`
	ExpiresAt   *time.Time              `json:"expiresAt,omitempty"`
	RevokedAt   *time.Time              `json:"revokedAt,omitempty"`
	DisabledAt  *time.Time              `json:"disabledAt,omitempty"`
	CreatedAt   time.Time               `json:"createdAt"`
	LastUsed    *time.Time              `json:"lastUsedAt,omitempty"`
	Status      string                  `json:"status"`
	Secret      string                  `json:"secret"`
}

type ApiTokenListInput struct {
	Offset int    `query:"offset" minimum:"0" default:"0"`
	Limit  int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	Status string `query:"status" enum:"active,disabled,expired,revoked,all"`
	Sort   string `query:"sort" maxLength:"32"`
}

type ApiTokenCreateInput struct {
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		Name        string                  `json:"name" minLength:"1" maxLength:"128"`
		Description string                  `json:"description" maxLength:"1024"`
		Scopes      []permissioncatalog.Key `json:"scopes"`
		ExpiresAt   *time.Time              `json:"expiresAt,omitempty"`
	}
}

type ApiTokenUpdateInput struct {
	ID        string `path:"id"`
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		Name         string     `json:"name" minLength:"1" maxLength:"128"`
		Description  string     `json:"description" maxLength:"1024"`
		ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
		NeverExpires bool       `json:"neverExpires,omitempty"`
	}
}

type ApiTokenPathInput struct {
	ID        string `path:"id"`
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
}

// ApiTokenBatchRevokeInput 是批量吊销令牌的请求：Idempotency-Key 复用既有
// 批量语义（稳定重放、冲突/进行中稳定错误码）。
type ApiTokenBatchRevokeInput struct {
	Origin         string `header:"Origin" required:"true"`
	CSRFToken      string `header:"X-CSRF-Token" required:"true"`
	IdempotencyKey string `header:"Idempotency-Key" required:"true" minLength:"1" maxLength:"128"`
	Body           struct {
		TokenIDs []string `json:"tokenIds" minLength:"1" maxLength:"100"`
	}
}

// MFA/TOTP（078）：绑定预览/确认/解绑与登录第二步验证输入输出。
type MfaEnrollResponse struct {
	Secret string `json:"secret"`
	URI    string `json:"uri"`
}

type MfaStatusResponse struct {
	Registered bool `json:"registered"`
}

type MfaConfirmResponse struct {
	RecoveryCodes []string `json:"recoveryCodes"`
}

type MfaCodeInput struct {
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		Code string `json:"code" minLength:"4" maxLength:"64"`
	}
}

type MfaVerifyInput struct {
	Origin string `header:"Origin" required:"true"`
	Body   struct {
		ChallengeID string `json:"challengeId" minLength:"1" maxLength:"128"`
		Code        string `json:"code" minLength:"4" maxLength:"64"`
	}
}

type SessionListInput struct {
	AccountID string `query:"accountId"`
	Offset    int    `query:"offset" minimum:"0" default:"0"`
	Limit     int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	Status    string `query:"status" enum:"all,active,revoked"`
	Sort      string `query:"sort" maxLength:"32"`
}

type SessionRevokeInput struct {
	AccountID string `query:"accountId"`
	Origin    string `header:"Origin" required:"true"`
	CSRFToken string `header:"X-CSRF-Token" required:"true"`
	Body      struct {
		IDHashes []string `json:"idHashes"`
	}
}
