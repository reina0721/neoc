package console

import (
	"context"
	"errors"
	"fmt"

	"github.com/reina0721/neoc/components/httpserver"
	"github.com/reina0721/neoc/components/reload"
	"github.com/reina0721/neoc/internal/kernel/config"
	"github.com/reina0721/neoc/pkg/logger"
)

func (g *applicationGeneration) Commit(ctx context.Context, previous reload.ActiveGeneration[config.Snapshot]) (reload.ActiveGeneration[config.Snapshot], error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.committed || g.settled {
		return nil, fmt.Errorf("application generation %d is already settled", g.id)
	}
	var previousGeneration *applicationGeneration
	if previous != nil {
		var ok bool
		previousGeneration, ok = previous.(*applicationGeneration)
		if !ok || previousGeneration.factory != g.factory {
			return nil, fmt.Errorf("previous application generation is incompatible")
		}
	}
	var previousRoute *httpserver.PreparedRoute
	var previousManagementRoute *httpserver.PreparedRoute
	if previousGeneration != nil {
		previousRoute = previousGeneration.route
		previousManagementRoute = previousGeneration.managementRoute
	}
	if g.messaging == nil || g.scheduler == nil {
		return nil, fmt.Errorf("application generation %d is missing admission resources", g.id)
	}
	if err := g.checkHTTPRunningLocked(); err != nil {
		return nil, err
	}
	if err := g.messaging.output.Control.OpenPublisher(ctx); err != nil {
		return nil, fmt.Errorf("open messaging publisher admission: %w", err)
	}
	// 消息准入可恢复。调度旧代撤销后不能重新激活，因此放在两个 HTTP 入口验证后的发布边界。
	g.messagingPrevious = previousGeneration
	if err := g.factory.messagingHub.CommitWith(ctx, g.messaging.output.Control, g.messaging.output.HandoffTimeout, func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := g.checkHTTPRunningLocked(); err != nil {
			return err
		}
		if err := httpserver.CommitTogether(
			func() error { return g.factory.scheduleHub.Commit(ctx, g.scheduler.output) },
			httpserver.Handoff{Next: g.route, Previous: previousRoute},
			httpserver.Handoff{Next: g.managementRoute, Previous: previousManagementRoute},
		); err != nil {
			return err
		}
		g.factory.logging.Replace(g.logger.value())
		g.committed = true
		g.current.Store(true)
		if previousGeneration != nil {
			previousGeneration.current.Store(false)
		}
		g.messagingPrevious = nil
		g.factory.setCurrent(g, previousGeneration)
		return nil
	}); err != nil {
		return nil, err
	}
	g.logger.value().Info("application HTTP admission committed",
		logger.Any("generation", g.id),
		logger.String("bound_address", g.route.Snapshot().BoundAddress),
		logger.String("management_bound_address", g.managementRoute.Snapshot().BoundAddress),
	)
	return g, nil
}

func (g *applicationGeneration) checkHTTPRunningLocked() error {
	select {
	case <-g.runDone:
		return errors.Join(errors.New("candidate HTTP server exited before publication"), g.runErr)
	case <-g.managementRunDone:
		return errors.Join(errors.New("candidate management HTTP server exited before publication"), g.managementRunErr)
	default:
		return nil
	}
}
