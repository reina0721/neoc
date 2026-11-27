package httpbinding

import (
	"context"

	"github.com/rin721/go-scaffold-template/internal/console/modules/auth/binding/http/contract"
	authservice "github.com/rin721/go-scaffold-template/internal/console/modules/auth/service"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
	"github.com/rin721/go-scaffold-template/pkg/httpx"
)

func auditEventResponse(item authservice.AuditEventView) contract.AuditEventViewResponse {
	return contract.AuditEventViewResponse{
		EventID: item.EventID, CorrelationID: item.CorrelationID,
		Operation: item.Operation, Action: string(item.Action), ActorKind: string(item.ActorKind),
		SubjectHash: item.SubjectHash, ResourceType: item.ResourceType, ResourceHash: item.ResourceHash,
		Decision: item.Decision, Outcome: item.Outcome, OccurredAt: item.OccurredAt,
	}
}

// List 返回筛选后的低敏审计事件，游标解析失败在 HTTP 边界呈现。
func (handler *Handler) List(ctx context.Context, in *contract.AuditListInput) (*contract.AuditListOutput, error) {
	filter, err := handler.queryFilter(in)
	if err != nil {
		return nil, httpx.NewProtocolProblemError(ctx, err)
	}
	var cursor *authservice.AuditCursor
	if in.Cursor != "" {
		decoded, err := authservice.DecodeAuditCursor(in.Cursor)
		if err != nil {
			return nil, httpx.NewProtocolProblemError(ctx, serviceError(err))
		}
		cursor = &decoded
	}
	result, err := handler.service.ListAuditEvents(ctx, filter, cursor, in.Limit)
	if err != nil {
		return nil, httpx.NewProtocolProblemError(ctx, serviceError(err))
	}
	items := make([]contract.AuditEventViewResponse, len(result.Items))
	for index, item := range result.Items {
		items[index] = auditEventResponse(item)
	}
	return &contract.AuditListOutput{
		CacheControl: "no-store",
		Body:         contract.AuditEventListResponse{Items: items, Limit: result.Limit, Total: result.Total, NextCursor: result.NextCursor, HasMore: result.HasMore},
	}, nil
}

// Read 返回单个低敏审计事件。
func (handler *Handler) Read(ctx context.Context, in *contract.AuditReadInput) (*contract.AuditDetailOutput, error) {
	item, err := handler.service.AuditEvent(ctx, in.EventID)
	if err != nil {
		return nil, httpx.NewProtocolProblemError(ctx, serviceError(err))
	}
	return &contract.AuditDetailOutput{CacheControl: "no-store", Body: auditEventResponse(item)}, nil
}

// HumaRegistration 绑定当代 Auth handler。
func HumaRegistration(handler *Handler) humabinding.Registration {
	return contract.Bind(handler)
}
