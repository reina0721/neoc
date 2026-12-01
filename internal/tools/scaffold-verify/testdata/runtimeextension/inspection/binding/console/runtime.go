// Package consolebinding 将数据库读取、定时任务和 HTTP 接入同一验收扩展。
package consolebinding

import (
	"context"
	"time"

	"example.org/inspection-service/inspection"
	"github.com/reina0721/neoc/internal/console/extensionapi"
	module "github.com/reina0721/neoc/internal/console/modules"
	iammigration "github.com/reina0721/neoc/internal/console/modules/iam/binding/migration"
	httpbinding "github.com/reina0721/neoc/internal/console/modules/inspection/binding/http"
	pkgdatabase "github.com/reina0721/neoc/pkg/database"
	"github.com/reina0721/neoc/pkg/schedule"
)

// NewRuntime 构造暂停的检查任务，只有当代被发布后才访问数据库。
func NewRuntime(database extensionapi.DatabaseAccess) (extensionapi.Runtime, error) {
	var monitor inspection.Monitor
	task, err := monitor.Bind(50*time.Millisecond, iammigration.CurrentVersion, func(ctx context.Context) (pkgdatabase.MigrationStatus, error) {
		var status pkgdatabase.MigrationStatus
		err := database.Use(ctx, func(client pkgdatabase.Client) error {
			var err error
			status, err = client.MigrationStatus(ctx, iammigration.TableName)
			return err
		})
		return status, err
	})
	if err != nil {
		return extensionapi.Runtime{}, err
	}
	return extensionapi.Runtime{
		Contribution: module.Contribution{ID: "inspection", Schedules: []schedule.Binding{task}},
		HTTP:         httpbinding.Bind(monitor.Completed),
	}, nil
}
