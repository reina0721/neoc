package schedule

import (
	"context"
	"errors"

	"github.com/reina0721/neoc/components/scheduler"
	"github.com/reina0721/neoc/internal/kernel/app/owned"
	"github.com/reina0721/neoc/internal/kernel/config"
)

// Open 根据当前选集准备调度器，由 Hub 在发布时开放任务准入。
func Open(ctx context.Context, snapshot config.Snapshot, dependencies scheduler.Dependencies, inactiveTasks []string) (Access, func(context.Context) error, error) {
	cfg, err := decode(snapshot)
	if err != nil {
		return nil, nil, err
	}
	for _, id := range inactiveTasks {
		delete(cfg.Tasks, id)
	}
	instance, err := scheduler.Prepare(ctx, cfg, dependencies)
	if err != nil {
		return nil, nil, err
	}
	if _, err := instance.Diagnostics(ctx); err != nil {
		return nil, nil, errors.Join(err, instance.Stop(ctx))
	}
	owner := owned.New(instance, func(ctx context.Context, r *scheduler.Runtime) error {
		err := r.Stop(ctx)
		if errors.Is(err, scheduler.ErrStopPending) {
			return errors.Join(owned.ErrDrainPending, err)
		}
		return err
	})
	return &access{delegate: owner}, owner.Close, nil
}
