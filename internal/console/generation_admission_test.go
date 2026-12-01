package console

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reina0721/neoc/internal/assembly"
	"github.com/reina0721/neoc/internal/console/extensionapi"
	"github.com/reina0721/neoc/internal/console/modules"
	"github.com/reina0721/neoc/internal/console/wiring"
	messagingapp "github.com/reina0721/neoc/internal/kernel/app/messaging"
	messagingfake "github.com/reina0721/neoc/internal/kernel/app/messaging/fake"
	scheduleapp "github.com/reina0721/neoc/internal/kernel/app/schedule"
	"github.com/reina0721/neoc/internal/kernel/config"
	"github.com/reina0721/neoc/pkg/extension"
	"github.com/reina0721/neoc/pkg/messaging"
	"github.com/reina0721/neoc/pkg/schedule"
)

func TestApplicationGenerationRejectsBackgroundAdmissionWithoutLosingCurrent(t *testing.T) {
	const (
		taskID     = "reports.summarize"
		routeID    = "reports.events"
		consumerID = "reports.reader"
	)
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.yaml")
	databasePath := filepath.Join(directory, "current.db")
	payload := generationConfig(directory, 120, 1<<20, databasePath)
	payload = strings.Replace(payload, "scheduler:\n  enabled: false", "scheduler:\n  enabled: true", 1)
	payload = strings.Replace(payload, "messaging:\n  enabled: false", `messaging:
  enabled: true
  providers:
    previous:
      driver: fake
  routes:
    reports.events:
      provider: previous
      routingKey: reports.generated
      queue: reports.generated
      importance: required`, 1)
	writeGenerationConfig(t, configPath, payload)
	coordinator, factory := newGenerationTestCoordinator(t, configPath)
	provider := messagingfake.New()
	factory.messagingFactories = []messagingapp.Factory{provider}
	addTestExtension(t, factory, assembly.Module{
		Module: extension.Module{ID: "reports", DefaultEnabled: true}, ScheduleTasks: []string{taskID}, MessageRoutes: []string{routeID},
	})

	contract, err := messaging.DefineContract(messaging.ContractSpec{
		ID: "reports.generated", Version: 1, ContentType: "application/json", MaxPayloadBytes: 1024,
		Fingerprint: "sha256:reports-generated",
	})
	if err != nil {
		t.Fatal(err)
	}
	delivery, err := messaging.NewDeliveryPolicy(3, 100*time.Millisecond, time.Second, time.Hour, messaging.DeadLetterRequired)
	if err != nil {
		t.Fatal(err)
	}
	concurrency, err := messaging.NewConcurrencyPolicy(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	trigger, err := schedule.FixedDelay(25*time.Millisecond, 0)
	if err != nil {
		t.Fatal(err)
	}
	var currentMessages, candidateMessages, candidateJobs atomic.Int64
	currentJob := make(chan struct{}, 1)
	preparingCandidate := false
	factory.runtimeExtensions = func(selection assembly.Selection, deps wiring.RuntimeDependencies) ([]extensionapi.Runtime, error) {
		selected, err := wiring.OptionalRuntimes(selection, deps)
		if err != nil {
			return nil, err
		}
		candidate := preparingCandidate
		consumer, err := messaging.BindConsumer(messaging.ConsumerSpec{
			ID: consumerID, Contract: contract.Ref(), Route: routeID, Delivery: delivery,
			Concurrency: concurrency, Importance: messaging.ImportanceRequired,
		}, func(context.Context, messaging.Message) error {
			if candidate {
				candidateMessages.Add(1)
			} else {
				currentMessages.Add(1)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		task, err := schedule.Bind(schedule.Spec{
			ID: taskID, Trigger: trigger, Coordination: schedule.Local(), Concurrency: schedule.SerialSkip(),
		}, func(context.Context) error {
			if candidate {
				candidateJobs.Add(1)
			} else {
				select {
				case currentJob <- struct{}{}:
				default:
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		return append(selected, extensionapi.Runtime{Contribution: module.Contribution{
			ID: "reports", Schedules: []schedule.Binding{task},
			Messages: messaging.Contribute([]messaging.Contract{contract}, nil, []messaging.ConsumerBinding{consumer}),
		}}), nil
	}
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := coordinator.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	previous := factory.currentGeneration()
	awaitOldJob := func() {
		t.Helper()
		select {
		case <-currentJob:
		case <-time.After(3 * time.Second):
			t.Fatal("旧代未运行已经发布的任务")
		}
	}
	awaitOldJob()

	preparingCandidate = true
	payload = strings.ReplaceAll(payload, "previous", "candidate")
	writeGenerationConfig(t, configPath, payload)
	snapshot, err := config.New(config.FileSource(configPath)).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := factory.Prepare(t.Context(), snapshot, previous)
	if err != nil {
		t.Fatal(err)
	}
	candidate := prepared.(*applicationGeneration)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := candidate.Abort(ctx); err != nil {
			t.Error(err)
		}
	})
	message, err := messaging.NewMessage(messaging.MessageSpec{
		ID: "019fef13-5508-7650-9ade-39b8173ba33a", Contract: contract.Ref(),
		OccurredAt: time.Now().UTC(), Payload: []byte("{}"),
	})
	if err != nil {
		t.Fatal(err)
	}
	rejected := errors.New("拒绝候选调度发布")
	candidate.scheduler.output = probeSchedulerActivation{
		Access: candidate.scheduler.output,
		probe: func(ctx context.Context) error {
			probeCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
			defer cancel()
			disposition, err := provider.Deliver(probeCtx, "candidate", consumerID, message, 0)
			if err != nil || disposition != messagingapp.DispositionDeferUncounted {
				return fmt.Errorf("候选投递处置为 %s，错误 %v", disposition, err)
			}
			return rejected
		},
	}
	if _, err := candidate.Commit(t.Context(), previous); !errors.Is(err, rejected) {
		t.Fatalf("Commit() = %v", err)
	}
	if err := candidate.Abort(t.Context()); err != nil {
		t.Fatal(err)
	}
	// 放弃可能已经缓存的执行通知，等待旧调度在回滚之后接续运行。
	select {
	case <-currentJob:
	default:
	}
	awaitOldJob()
	if disposition, err := provider.Deliver(t.Context(), "previous", consumerID, message, 0); err != nil || disposition != messagingapp.DispositionAck {
		t.Fatalf("previous delivery = %s, %v", disposition, err)
	}
	if currentMessages.Load() != 1 || candidateMessages.Load() != 0 || candidateJobs.Load() != 0 {
		t.Fatalf("消息执行数（旧/候选）= %d/%d，候选任务执行数 = %d", currentMessages.Load(), candidateMessages.Load(), candidateJobs.Load())
	}
	if factory.currentGeneration() != previous || listTodos(t, previous.BoundAddress()) != http.StatusOK {
		t.Fatal("旧代业务 HTTP 未保持可用")
	}
	if response := doJSON(t, previous.managementRoute.Snapshot().BoundAddress, http.MethodGet, "/build", "", "", ""); response.code != http.StatusOK {
		t.Fatalf("旧代管理 HTTP 状态 = %d", response.code)
	}
}

type probeSchedulerActivation struct {
	scheduleapp.Access
	probe func(context.Context) error
}

func (activation probeSchedulerActivation) Activate(ctx context.Context, _ func() error) error {
	return activation.Access.Activate(ctx, func() error { return activation.probe(ctx) })
}
