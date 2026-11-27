package console

import (
	"context"
	"fmt"
	"slices"

	"github.com/reina0721/neoc/components/scheduler"
	"github.com/reina0721/neoc/internal/assembly"
	module "github.com/reina0721/neoc/internal/console/modules"
	cacheapp "github.com/reina0721/neoc/internal/kernel/app/cache"
	scheduleapp "github.com/reina0721/neoc/internal/kernel/app/schedule"
)

// validateBackgroundBindings 在启动参与者前核对任务和路由的归属。多个模块可以消费同一已启用路由。
func validateBackgroundBindings(catalog assembly.Catalog, selected assembly.Selection, contributions []module.Contribution) error {
	declarations := catalog.Modules()
	routeOwners := make(map[string]assembly.ID)
	for _, declaration := range declarations {
		for _, route := range declaration.MessageRoutes {
			routeOwners[route] = declaration.ID
		}
	}
	contributing := make(map[assembly.ID]struct{}, len(contributions))
	for _, contribution := range contributions {
		id := assembly.ID(contribution.ID)
		declaration, known := catalog.Lookup(id)
		if !known || !selected.Enabled(id) {
			return fmt.Errorf("runtime contribution %q has no enabled extension", id)
		}
		contributing[id] = struct{}{}
		if !declaration.Required && len(contribution.Participants) != 0 {
			return fmt.Errorf("optional extension %q must use scheduler or messaging admission for background work", id)
		}
		var tasks []string
		for _, task := range contribution.Schedules {
			tasks = append(tasks, string(task.ID()))
		}
		slices.Sort(tasks)
		slices.Sort(declaration.ScheduleTasks)
		if !slices.Equal(tasks, declaration.ScheduleTasks) {
			return fmt.Errorf("extension %q declares schedule tasks %v and supplied %v", id, declaration.ScheduleTasks, tasks)
		}
		ownedRoutes := make(map[string]struct{}, len(declaration.MessageRoutes))
		checkRoute := func(route string) error {
			owner, exists := routeOwners[route]
			if !exists || !selected.Enabled(owner) {
				return fmt.Errorf("extension %q requires messaging route %q with an enabled owner", id, route)
			}
			if owner == id {
				ownedRoutes[route] = struct{}{}
			}
			return nil
		}
		for _, producer := range contribution.Messages.Producers() {
			if err := checkRoute(string(producer.Route())); err != nil {
				return err
			}
		}
		for _, consumer := range contribution.Messages.Consumers() {
			if err := checkRoute(string(consumer.Route())); err != nil {
				return err
			}
		}
		for _, route := range declaration.MessageRoutes {
			if _, bound := ownedRoutes[route]; !bound {
				return fmt.Errorf("extension %q declares messaging route %q without a producer or consumer binding", id, route)
			}
		}
	}
	for _, declaration := range declarations {
		if !selected.Enabled(declaration.ID) || len(declaration.ScheduleTasks)+len(declaration.MessageRoutes) == 0 {
			continue
		}
		if _, exists := contributing[declaration.ID]; !exists {
			return fmt.Errorf("extension %q declares background bindings without a runtime contribution", declaration.ID)
		}
	}
	return nil
}

func (generation *applicationGeneration) prepareBackground(ctx context.Context, contributions []module.Contribution) error {
	f := generation.factory
	schedules, messages, err := module.BackgroundBindings(contributions...)
	if err != nil {
		return fmt.Errorf("collect application module background bindings: %w", err)
	}
	if err := validateBackgroundBindings(generation.blueprint.extensions, generation.selected.Selection, contributions); err != nil {
		return err
	}
	if err := generation.messaging.output.Control.Freeze(messages); err != nil {
		return fmt.Errorf("freeze messaging candidate: %w", err)
	}
	coordinationManager, err := cacheapp.Coordination(generation.cache.value())
	if err != nil {
		return fmt.Errorf("compose scheduler coordination: %w", err)
	}
	schedulerDefinition, err := scheduleapp.Definition(scheduler.Dependencies{
		ApplicationName: f.applicationName, Generation: generation.id,
		Logger: generation.logger.value(), Clock: f.clock, Execution: generation.execution.value(), Coordination: coordinationManager,
		Telemetry: generation.telemetry.output, Bindings: schedules,
		ReportFailure: generation.reportScheduleFailure,
	}, generation.selected.inactiveTasks)
	if err != nil {
		return fmt.Errorf("define scheduler app: %w", err)
	}
	generation.scheduler, err = startImmutableComponent(ctx, generation.snapshot, f.logging, schedulerDefinition)
	if err != nil {
		return fmt.Errorf("start scheduler candidate: %w", err)
	}
	generation.resourceStats.Built = append(generation.resourceStats.Built, "scheduler")
	for _, contribution := range contributions {
		for _, participant := range contribution.Participants {
			if err := participant.Start(ctx); err != nil {
				return fmt.Errorf("start generation participant %s: %w", participant.Name(), err)
			}
			generation.participants = append(generation.participants, participant)
		}
	}

	return nil
}
