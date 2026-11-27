// Package worker 演示独立工程通过 Supervisor 托管内存工作队列。
package worker

import (
	"context"

	"github.com/rin721/go-scaffold-template/pkg/supervisor"
)

func newWorker(jobs <-chan func(context.Context) error, participants ...supervisor.Participant) (*supervisor.Supervisor, error) {
	host, err := supervisor.New(supervisor.Config{}, participants...)
	if err != nil {
		return nil, err
	}
	ready := make(chan struct{})
	err = host.AddRunner(supervisor.Task{
		Name: "jobs", Ready: ready,
		Run: func(ctx context.Context) error {
			close(ready)
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case job, open := <-jobs:
					if !open {
						return nil
					}
					if err := job(ctx); err != nil {
						return err
					}
				}
			}
		},
	})
	if err != nil {
		return nil, err
	}
	return host, nil
}
