// Package consolebinding 将数据库读取、定时任务和 HTTP 接入同一验收扩展。
package consolebinding

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/reina0721/neoc/internal/console/extensionapi"
	module "github.com/reina0721/neoc/internal/console/modules"
	iammigration "github.com/reina0721/neoc/internal/console/modules/iam/binding/migration"
	httpbinding "github.com/reina0721/neoc/internal/console/modules/inspection/binding/http"
	pkgdatabase "github.com/reina0721/neoc/pkg/database"
	"github.com/reina0721/neoc/pkg/schedule"
)

// NewRuntime 构造暂停的检查任务，只有当代被发布后才访问数据库。
func NewRuntime(database extensionapi.DatabaseAccess) (extensionapi.Runtime, error) {
	trigger, err := schedule.FixedDelay(50*time.Millisecond, 0)
	if err != nil {
		return extensionapi.Runtime{}, err
	}
	var completed atomic.Uint64
	task, err := schedule.Bind(schedule.Spec{
		ID: "inspection.inspect", Trigger: trigger, Coordination: schedule.Local(), Concurrency: schedule.SerialSkip(),
	}, func(ctx context.Context) error {
		return database.Use(ctx, func(client pkgdatabase.Client) error {
			status, err := client.MigrationStatus(ctx, iammigration.TableName)
			if err != nil {
				return err
			}
			if status.Empty || status.Dirty {
				return fmt.Errorf("IAM schema is unavailable")
			}
			completed.Add(1)
			return nil
		})
	})
	if err != nil {
		return extensionapi.Runtime{}, err
	}
	return extensionapi.Runtime{
		Contribution: module.Contribution{ID: "inspection", Schedules: []schedule.Binding{task}},
		HTTP:         httpbinding.Bind(completed.Load),
	}, nil
}
