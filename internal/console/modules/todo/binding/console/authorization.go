package consolebinding

import (
	"context"
	"errors"
	"fmt"

	"github.com/rin721/go-scaffold-template/internal/console/extensionapi"
	authmodel "github.com/rin721/go-scaffold-template/internal/console/modules/auth/model"
	todohandler "github.com/rin721/go-scaffold-template/internal/console/modules/todo/handler"
	todoservice "github.com/rin721/go-scaffold-template/internal/console/modules/todo/service"
)

// todoAuthorizerAdapter 只负责在两个项目自有模块契约之间映射。
type todoAuthorizerAdapter struct {
	authorizeAction extensionapi.AuthorizeAction
}

func newTodoAuthorizerAdapter(authorizeAction extensionapi.AuthorizeAction) (todoservice.Authorizer, error) {
	if authorizeAction == nil {
		return nil, fmt.Errorf("auth service for Todo is nil")
	}
	return todoAuthorizerAdapter{authorizeAction: authorizeAction}, nil
}

func (a todoAuthorizerAdapter) Enforce(
	ctx context.Context,
	actor todoservice.Actor,
	action todoservice.Action,
	resource todoservice.ResourceFacts,
) error {
	principal, ok := authmodel.PrincipalFromContext(ctx)
	if !ok || principal.Subject != actor.Subject {
		return todoservice.ErrPermissionDenied
	}
	if err := a.authorizeAction(ctx, principal, authmodel.Action(action), authmodel.ResourceFacts{
		Type: "todo", ID: resource.ID, OwnerSubject: resource.OwnerSubject,
	}); err != nil {
		if errors.Is(err, authmodel.ErrPermissionDenied) || errors.Is(err, authmodel.ErrUnauthenticated) {
			return todoservice.ErrPermissionDenied
		}
		return err
	}
	return nil
}

func todoActor(principal authmodel.Principal) todoservice.Actor {
	scopes := make([]string, len(principal.Scopes))
	for index, scope := range principal.Scopes {
		scopes[index] = string(scope)
	}
	return todoservice.Actor{Subject: principal.Subject, Kind: string(principal.Kind), Scopes: scopes}
}

// todoActorAccessAdapter 只把 Auth request context 映射为 Todo Actor。
type todoActorAccessAdapter struct{}

func (todoActorAccessAdapter) Actor(ctx context.Context) (todoservice.Actor, bool) {
	principal, ok := authmodel.PrincipalFromContext(ctx)
	if !ok {
		return todoservice.Actor{}, false
	}
	return todoActor(principal), true
}

var _ todoservice.Authorizer = todoAuthorizerAdapter{}
var _ todohandler.ActorAccess = todoActorAccessAdapter{}
