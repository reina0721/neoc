package schedule

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"github.com/rin721/go-scaffold-template/components/scheduler"
	"github.com/rin721/go-scaffold-template/internal/kernel/app"
	"github.com/rin721/go-scaffold-template/internal/kernel/config"
)

const (
	ID         app.ID = "scheduler"
	ConfigPath        = "scheduler"
)

const consoleCoordinationNamespace = "go-scaffold-template:scheduler"

func defaultConfig() scheduler.Config {
	value := scheduler.DefaultConfig()
	value.Coordination.Namespace = consoleCoordinationNamespace
	return value
}

func decode(snapshot config.Snapshot) (scheduler.Config, error) {
	resolved := defaultConfig()
	if err := snapshot.DecodeSection(ConfigPath, &resolved); err != nil {
		return scheduler.Config{}, fmt.Errorf("decode scheduler configuration: %w", err)
	}
	return resolved.Normalize()
}

// Configuration 返回 scheduler 配置节的唯一 authority。
func Configuration() config.Binding {
	return config.Binding{
		CapabilityID: string(ID), ConfigPath: ConfigPath, Contract: defaults{},
		Validate: func(snapshot config.Snapshot) error { _, err := decode(snapshot); return err },
	}
}

type defaults struct{}

func (defaults) Defaults(ctx context.Context) (config.Object, config.Control, error) {
	if ctx == nil {
		return nil, config.Continue, app.ErrNilContext
	}
	if err := ctx.Err(); err != nil {
		return nil, config.Continue, err
	}
	value := defaultConfig()
	maxConcurrency, err := config.Number(strconv.Itoa(value.MaxConcurrency))
	if err != nil {
		return nil, config.Continue, err
	}
	fields := config.Object{
		config.FieldOf("enabled", config.Bool(value.Enabled)),
		config.FieldOf("timezone", config.String(value.Timezone)),
		config.FieldOf("maxConcurrency", maxConcurrency),
		config.FieldOf("shutdownTimeout", config.Duration(value.ShutdownTimeout)),
		config.FieldOf("occurrenceRetention", config.Duration(value.OccurrenceRetention)),
		config.FieldOf("coordination", config.ObjectValue(config.Object{
			config.FieldOf("namespace", config.String(value.Coordination.Namespace)),
			config.FieldOf("leaseTTL", config.Duration(value.Coordination.LeaseTTL)),
			config.FieldOf("renewInterval", config.Duration(value.Coordination.RenewInterval)),
			config.FieldOf("acquireTimeout", config.Duration(value.Coordination.AcquireTimeout)),
			config.FieldOf("retryMin", config.Duration(value.Coordination.RetryMin)),
			config.FieldOf("retryMax", config.Duration(value.Coordination.RetryMax)),
		})),
	}
	if len(value.Tasks) > 0 {
		ids := make([]string, 0, len(value.Tasks))
		for id := range value.Tasks {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		taskFields := make([]config.Field, 0, len(ids))
		for _, id := range ids {
			override := value.Tasks[id]
			values := make([]config.Field, 0, 2)
			if override.Enabled != nil {
				values = append(values, config.FieldOf("enabled", config.Bool(*override.Enabled)))
			}
			if override.UnavailablePolicy != "" {
				values = append(values, config.FieldOf("unavailablePolicy", config.String(string(override.UnavailablePolicy))))
			}
			taskFields = append(taskFields, config.FieldOf(id, config.ObjectValue(config.Object(values))))
		}
		fields = append(fields, config.FieldOf("tasks", config.ObjectValue(config.Object(taskFields))))
	}
	return fields, config.Continue, nil
}

var _ config.DefaultContract = defaults{}
