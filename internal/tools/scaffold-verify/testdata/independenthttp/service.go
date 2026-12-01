package notes

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"example.org/inspection-service/inspection"
	"github.com/reina0721/neoc/components/scheduler"
	"github.com/reina0721/neoc/pkg/clock"
	"github.com/reina0721/neoc/pkg/database"
	"github.com/reina0721/neoc/pkg/execution"
	"github.com/reina0721/neoc/pkg/extension"
	"github.com/reina0721/neoc/pkg/httpx"
	"github.com/reina0721/neoc/pkg/logger"
	"github.com/reina0721/neoc/pkg/observability"
	"github.com/reina0721/neoc/pkg/schedule"
	"github.com/reina0721/neoc/pkg/supervisor"
)

const (
	inspectionID extension.ID = "inspection"
	stopTimeout               = 5 * time.Second
)

// Service 暴露进程就绪、运行结果和实际监听地址，供消费方管理。
type Service struct {
	Host *supervisor.Supervisor
	HTTP *httpx.Server
}

// New 按选集绑定路由和巡检，构造期间不获取监听器或数据库连接。
func New(dbConfig database.Config, address string, overrides map[extension.ID]bool, log logger.Logger) (*Service, error) {
	catalog, err := extension.NewCatalog([]extension.Module{{ID: inspectionID, DefaultEnabled: true}})
	if err != nil {
		return nil, err
	}
	selected, err := catalog.Resolve(overrides)
	if err != nil {
		return nil, err
	}
	store := &notesStore{config: dbConfig}
	router := http.NewServeMux()
	router.HandleFunc("POST /notes/{id}", store.create)
	router.HandleFunc("GET /notes/{id}", store.read)
	owners := []supervisor.Participant{store}
	var jobs *inspectionJobs
	if selected.Enabled(inspectionID) {
		var monitor inspection.Monitor
		task, err := monitor.Bind(50*time.Millisecond, schemaVersion, func(ctx context.Context) (database.MigrationStatus, error) {
			return store.db.Client().MigrationStatus(ctx, schemaTable)
		})
		if err != nil {
			return nil, err
		}
		if log == nil {
			return nil, errors.New("inspection requires a logger")
		}
		jobs = &inspectionJobs{binding: task, failed: make(chan error, 1), log: log}
		owners = append(owners, jobs)
		router.HandleFunc("GET /inspection", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			http.ServeContent(w, r, "count.txt", time.Time{}, strings.NewReader(strconv.FormatUint(monitor.Completed(), 10)))
		})
	}
	cfg := httpx.DefaultServerConfig()
	cfg.Addr = address
	server, err := httpx.NewServer(&cfg, router)
	if err != nil {
		return nil, err
	}
	host, err := supervisor.New(supervisor.Config{ShutdownTimeout: stopTimeout}, append(owners, server)...)
	if err != nil {
		return nil, err
	}
	if err := host.AddRunner(supervisor.Task{Name: "serve", Run: server.Run, Ready: server.Running()}); err != nil {
		return nil, err
	}
	if jobs != nil {
		if err := host.AddTask("inspection-failures", func(ctx context.Context) error {
			select {
			case err := <-jobs.failed:
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		}); err != nil {
			return nil, err
		}
	}
	return &Service{Host: host, HTTP: server}, nil
}

type inspectionJobs struct {
	binding schedule.Binding
	runtime *scheduler.Runtime
	failed  chan error
	log     logger.Logger
}

func (*inspectionJobs) Name() string { return "inspection-scheduler" }
func (jobs *inspectionJobs) Start(ctx context.Context) error {
	cfg := scheduler.DefaultConfig()
	cfg.Enabled = true
	cfg.ShutdownTimeout = 2 * time.Second
	runtime, err := scheduler.Prepare(ctx, cfg, scheduler.Dependencies{
		Clock: clock.System(), Logger: jobs.log, Execution: execution.NewExecutor(execution.NewMemoryStore()),
		Telemetry: directObserver{}, Bindings: []schedule.Binding{jobs.binding},
		ReportFailure: func(err error) {
			select {
			case jobs.failed <- err:
			default:
			}
		},
	})
	if err != nil {
		return err
	}
	if err := runtime.Activate(ctx, nil); err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		return errors.Join(err, runtime.Stop(cleanup))
	}
	jobs.runtime = runtime
	return nil
}
func (jobs *inspectionJobs) Stop(ctx context.Context) error { return jobs.runtime.Stop(ctx) }

type directObserver struct{}

func (directObserver) Observe(ctx context.Context, _ observability.Work, run observability.WorkFunc) error {
	return run(ctx)
}
