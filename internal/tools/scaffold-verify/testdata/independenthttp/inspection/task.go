// Package inspection 提供两个产品共用的 schema 巡检任务，版本查询和 HTTP 呈现由产品注入。
package inspection

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/reina0721/neoc/pkg/database"
	"github.com/reina0721/neoc/pkg/schedule"
)

// Monitor 保存成功完成的检查次数，仅在本次运行周期内有效。
type Monitor struct{ completed atomic.Uint64 }

// Completed 返回已通过 schema 检查的次数。
func (m *Monitor) Completed() uint64 { return m.completed.Load() }

// Bind 绑定业务所需的版本和数据库查询，只有调度器准入后才读取版本。
func (m *Monitor) Bind(interval time.Duration, expected uint, read func(context.Context) (database.MigrationStatus, error)) (schedule.Binding, error) {
	if expected == 0 || read == nil {
		return schedule.Binding{}, errors.New("inspection requires a schema version and reader")
	}
	trigger, err := schedule.FixedDelay(interval, 0)
	if err != nil {
		return schedule.Binding{}, err
	}
	return schedule.Bind(schedule.Spec{ID: "inspection.inspect", Trigger: trigger, Coordination: schedule.Local(), Concurrency: schedule.SerialSkip()}, func(ctx context.Context) error {
		state, err := read(ctx)
		if err != nil {
			return err
		}
		if state.Empty || state.Dirty || state.Version != expected {
			return fmt.Errorf("incompatible schema version %d (expected %d)", state.Version, expected)
		}
		m.completed.Add(1)
		return nil
	})
}
