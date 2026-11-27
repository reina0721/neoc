// Package contract 保存 Auth 审计接口的 Huma 声明和协议数据结构。
package contract

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	authmodel "github.com/rin721/go-scaffold-template/internal/console/modules/auth/model"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
)

const (
	// opAuditList 是审计只读查询的 operation ID。
	opAuditList = "auth.audit.list"
	// opAuditRead 是单个低敏审计详情的 operation ID。
	opAuditRead = "auth.audit.read"
)

// AuditEventViewResponse 是低敏审计事件视图；subject/resource 只暴露摘要。
type AuditEventViewResponse struct {
	EventID       uint64                   `json:"eventId"`
	CorrelationID string                   `json:"correlationId,omitempty"`
	Operation     string                   `json:"operation,omitempty"`
	Action        string                   `json:"action,omitempty"`
	ActorKind     string                   `json:"actorKind,omitempty"`
	SubjectHash   string                   `json:"subjectHash,omitempty"`
	ResourceType  string                   `json:"resourceType,omitempty"`
	ResourceHash  string                   `json:"resourceHash,omitempty"`
	Decision      authmodel.DecisionReason `json:"decision"`
	Outcome       authmodel.AuditOutcome   `json:"outcome"`
	OccurredAt    time.Time                `json:"occurredAt"`
}

type AuditEventListResponse struct {
	Items      []AuditEventViewResponse `json:"items"`
	Limit      int                      `json:"limit"`
	Total      int64                    `json:"total"`
	NextCursor string                   `json:"nextCursor,omitempty"`
	HasMore    bool                     `json:"hasMore"`
}

type AuditListInput struct {
	Cursor        string `query:"cursor"`
	Limit         int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	CorrelationID string `query:"correlationId"`
	Operation     string `query:"operation"`
	Action        string `query:"action"`
	Outcome       string `query:"outcome"`
	ActorKind     string `query:"actorKind"`
	SubjectHash   string `query:"subjectHash"`
	ResourceType  string `query:"resourceType"`
	Since         string `query:"since"`
	Until         string `query:"until"`
}

type AuditReadInput struct {
	EventID uint64 `path:"eventId" minimum:"1"`
}

// AuditListOutput 是审计查询的 HTTP 响应 envelope。
type AuditListOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         AuditEventListResponse
}

type AuditDetailOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         AuditEventViewResponse
}

// Operations 是真实请求调用的审计操作。
type Operations interface {
	List(context.Context, *AuditListInput) (*AuditListOutput, error)
	Read(context.Context, *AuditReadInput) (*AuditDetailOutput, error)
}

// Registration 生成离线契约注册。
func Registration() humabinding.Registration {
	return Bind(nil)
}

// Bind 将相同的协议声明绑定到当代审计处理器。
func Bind(operations Operations) humabinding.Registration {
	return func(api huma.API) { register(api, operations) }
}

// register 注册 Auth 低敏审计查询的 typed HTTP 契约。
func register(api huma.API, operations Operations) {
	operation := humabinding.JSONDefinition(huma.Operation{
		OperationID: opAuditList, Method: http.MethodGet, Path: "/api/v1/auth/audit",
		Tags: []string{"Auth"},
	}, humabinding.Definition{
		ID: opAuditList, Method: http.MethodGet, Path: "/api/v1/auth/audit",
		Security: humabinding.SecurityWebUISession, Policy: humabinding.PolicyProtected,
		Scope: string(authmodel.ScopeAuditRead), Action: "list",
	})
	huma.Register(api, operation, func(ctx context.Context, in *AuditListInput) (*AuditListOutput, error) {
		return operations.List(ctx, in)
	})

	detail := humabinding.JSONDefinition(huma.Operation{
		OperationID: opAuditRead, Method: http.MethodGet, Path: "/api/v1/auth/audit/{eventId}", Tags: []string{"Auth"},
	}, humabinding.Definition{
		ID: opAuditRead, Method: http.MethodGet, Path: "/api/v1/auth/audit/{eventId}",
		Security: humabinding.SecurityWebUISession, Policy: humabinding.PolicyProtected,
		Scope: string(authmodel.ScopeAuditRead), Action: "read",
	})
	huma.Register(api, detail, func(ctx context.Context, in *AuditReadInput) (*AuditDetailOutput, error) {
		return operations.Read(ctx, in)
	})
}
