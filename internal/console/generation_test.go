package console

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rin721/go-scaffold-template/internal/kernel"
	databaseapp "github.com/rin721/go-scaffold-template/internal/kernel/app/database"
	scheduleapp "github.com/rin721/go-scaffold-template/internal/kernel/app/schedule"
	kernelcomposition "github.com/rin721/go-scaffold-template/internal/kernel/composition"
	"github.com/rin721/go-scaffold-template/internal/kernel/config"
	kernellogging "github.com/rin721/go-scaffold-template/internal/kernel/logging"
	authmigration "github.com/rin721/go-scaffold-template/internal/module/auth/binding/migration"
	iammigration "github.com/rin721/go-scaffold-template/internal/module/iam/binding/migration"
	navigationmigration "github.com/rin721/go-scaffold-template/internal/module/navigation/binding/migration"
	organizationmigration "github.com/rin721/go-scaffold-template/internal/module/organization/binding/migration"
	migrationbinding "github.com/rin721/go-scaffold-template/internal/module/todo/binding/migration"
	"github.com/rin721/go-scaffold-template/pkg/clock"
	pkgdatabase "github.com/rin721/go-scaffold-template/pkg/database"
	dbmigrate "github.com/rin721/go-scaffold-template/pkg/database/migrate"
	"github.com/rin721/go-scaffold-template/pkg/logger"
)

func TestApplicationGenerationKeepsTerminalCleanupFailure(t *testing.T) {
	want := errors.New("cleanup failed")
	generation := &applicationGeneration{committed: true, settled: true, terminalErr: want}

	if err := generation.Stop(t.Context()); !errors.Is(err, want) {
		t.Fatalf("Stop() error = %v, want terminal cleanup failure", err)
	}
	if err := generation.Retire(t.Context()); !errors.Is(err, want) {
		t.Fatalf("Retire() error = %v, want terminal cleanup failure", err)
	}
}

func TestApplicationGenerationReloadsTodoAndHTTPWithoutRestart(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.yaml")
	payload := generationConfig(directory, 120, 1<<20, filepath.Join(directory, "todo.db"))
	writeGenerationConfig(t, configPath, payload)

	coordinator, factory := newGenerationTestCoordinator(t, configPath)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := coordinator.Stop(ctx); err != nil {
			t.Errorf("Stop() error = %v", err)
		}
	})
	initial := coordinator.Diagnostics()
	if initial.CurrentGeneration != 1 || initial.ConfiguredAddress != "127.0.0.1:0" || initial.BoundAddress == "" ||
		fmt.Sprint(initial.ResourceBuilt) != fmt.Sprint([]string{"logger", "database", "cache", "i18n", "storage", "observability.metrics", "observability.telemetry", "application.alerting", "execution", "messaging", "todo", "scheduler", "auth", "iam", "organization", "navigation", "ops", "http"}) {
		t.Fatalf("initial diagnostics = %#v", initial)
	}
	if status := createTodo(t, initial.BoundAddress, strings.Repeat("x", 100)); status != http.StatusCreated {
		t.Fatalf("initial create status = %d, want 201", status)
	}
	if status := listTodos(t, initial.BoundAddress); status != http.StatusOK {
		t.Fatalf("initial list status = %d, want 200", status)
	}
	assertMetricCount(t, factory, "listTodos", 1)
	largeHeader := strings.Repeat("h", 1280<<10)
	if status := listTodosWithHeader(t, initial.BoundAddress, largeHeader); status != http.StatusRequestHeaderFieldsTooLarge {
		t.Fatalf("initial large-header status = %d, want 431", status)
	}

	updated := generationConfig(directory, 80, 2<<20, filepath.Join(directory, "todo.db"))
	writeGenerationConfig(t, configPath, updated)
	result, err := coordinator.Reload(t.Context())
	if err != nil {
		t.Fatalf("Reload() error = %v", err)
	}
	if !result.Applied || result.PreviousGeneration != 1 || result.CurrentGeneration != 2 {
		t.Fatalf("Reload() result = %#v", result)
	}
	if fmt.Sprint(result.ChangedSections) != fmt.Sprint([]string{"http", "todo"}) {
		t.Fatalf("changed sections = %#v", result.ChangedSections)
	}
	after := coordinator.Diagnostics()
	if after.BoundAddress != initial.BoundAddress || after.CurrentGeneration != 2 || !after.Ready {
		t.Fatalf("reloaded diagnostics = %#v, initial = %#v", after, initial)
	}
	if fmt.Sprint(after.ResourceReused) != fmt.Sprint([]string{"logger", "database", "cache", "i18n", "storage", "observability.metrics", "execution"}) ||
		fmt.Sprint(after.ResourceBuilt) != fmt.Sprint([]string{"observability.telemetry", "application.alerting", "messaging", "todo", "scheduler", "auth", "iam", "organization", "navigation", "ops", "http"}) {
		t.Fatalf("reloaded resource diagnostics = %#v", after)
	}
	if status := createTodo(t, after.BoundAddress, strings.Repeat("x", 100)); status != http.StatusBadRequest {
		t.Fatalf("reloaded create status = %d, want 400", status)
	}
	if status := listTodos(t, after.BoundAddress); status != http.StatusOK {
		t.Fatalf("reloaded list status = %d, want 200", status)
	}
	assertMetricCount(t, factory, "listTodos", 2)
	if status := listTodosWithHeader(t, after.BoundAddress, largeHeader); status != http.StatusOK {
		t.Fatalf("reloaded large-header status = %d, want 200", status)
	}
}

func TestScheduleFailureUsesExistingGenerationFailureChannel(t *testing.T) {
	manager, err := kernellogging.New(logger.Noop())
	if err != nil {
		t.Fatalf("logging.New() error = %v", err)
	}
	factory, err := newApplicationGenerationFactory(manager, "test", clock.System())
	if err != nil {
		t.Fatalf("newApplicationGenerationFactory() error = %v", err)
	}
	cause := errors.New("coordination fatal")
	generation := &applicationGeneration{id: 7, factory: factory}
	generation.reportScheduleFailure(cause)
	select {
	case failure := <-factory.Failures():
		t.Fatalf("unpublished generation reported fatal scheduler failure: %v", failure)
	default:
	}
	generation.current.Store(true)
	generation.reportScheduleFailure(cause)
	select {
	case failure := <-factory.Failures():
		if !errors.Is(failure, cause) {
			t.Fatalf("failure=%v should preserve scheduler cause", failure)
		}
	case <-time.After(time.Second):
		t.Fatal("scheduler failure did not enter the existing generation monitor channel")
	}
	generation.stopping.Store(true)
	generation.reportScheduleFailure(cause)
	select {
	case failure := <-factory.Failures():
		t.Fatalf("stopping generation reported scheduler failure: %v", failure)
	default:
	}
}

func TestAllConfigurationSectionsCommitOneGeneration(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.yaml")
	payload := generationConfig(directory, 120, 1<<20, filepath.Join(directory, "todo.db"))
	writeGenerationConfig(t, configPath, payload)
	coordinator, factory := newGenerationTestCoordinator(t, configPath)
	blueprint := factory.blueprint
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = coordinator.Stop(ctx)
	}()
	nextDatabase := filepath.Join(directory, "next.db")
	prepareTodoSchema(t, nextDatabase)
	updated := strings.Replace(payload, "level: info", "level: debug", 1)
	updated = strings.Replace(updated, filepath.ToSlash(filepath.Join(directory, "todo.db")), filepath.ToSlash(nextDatabase), 1)
	updated = strings.Replace(updated, "tagPrefix: generation-a", "tagPrefix: generation-b", 1)
	updated = strings.Replace(updated, "defaultLanguage: zh-CN", "defaultLanguage: en-US", 1)
	updated = strings.Replace(updated, filepath.ToSlash(filepath.Join(directory, "storage")), filepath.ToSlash(filepath.Join(directory, "storage-next")), 1)
	updated = strings.Replace(updated, "maxHeaderBytes: 1048576", "maxHeaderBytes: 2097152", 1)
	updated = strings.Replace(updated, "titleMaxRunes: 120", "titleMaxRunes: 80", 1)
	updated = strings.Replace(updated, "anonymousSubject: generation-a", "anonymousSubject: generation-b", 1)
	updated = strings.Replace(updated, "maxInFlight: 16", "maxInFlight: 8", 1)
	updated = strings.Replace(updated, "serviceName: generation-a", "serviceName: generation-b", 1)
	writeGenerationConfig(t, configPath, updated)
	result, err := coordinator.Reload(t.Context())
	if err != nil {
		t.Fatalf("Reload() error = %v", err)
	}
	wantSections := []string{"logger", "database", "cache", "i18n", "storage", "http", "auth", "todo", "management", "observability"}
	if !result.Applied || result.PreviousGeneration != 1 || result.CurrentGeneration != 2 || fmt.Sprint(result.ChangedSections) != fmt.Sprint(wantSections) {
		t.Fatalf("Reload() result = %#v", result)
	}
	if diagnostics := coordinator.Diagnostics(); diagnostics.CurrentGeneration != 2 || diagnostics.CandidateGeneration != 0 || fmt.Sprint(diagnostics.ResourceReused) != fmt.Sprint([]string{"observability.metrics", "execution"}) {
		t.Fatalf("Diagnostics() = %#v", diagnostics)
	}
	if blueprint == nil || factory.blueprint != blueprint || factory.currentGeneration().blueprint != blueprint {
		t.Fatal("reload rebuilt or replaced the startup application blueprint")
	}
}

func TestApplicationGenerationRejectsDatabaseWithoutSchemaAndKeepsCurrent(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.yaml")
	writeGenerationConfig(t, configPath, generationConfig(directory, 120, 1<<20, filepath.Join(directory, "current.db")))
	coordinator, _ := newGenerationTestCoordinator(t, configPath)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = coordinator.Stop(ctx)
	}()
	before := coordinator.Diagnostics()
	writeGenerationConfig(t, configPath, generationConfig(directory, 120, 1<<20, filepath.Join(directory, "empty.db")))
	result, err := coordinator.Reload(t.Context())
	if err == nil || !strings.Contains(err.Error(), "version is too old") || result.Applied {
		t.Fatalf("Reload(empty schema) = %#v, %v", result, err)
	}
	after := coordinator.Diagnostics()
	if after.CurrentGeneration != before.CurrentGeneration || after.BoundAddress != before.BoundAddress || !after.Ready {
		t.Fatalf("diagnostics changed after rejection: before=%#v after=%#v", before, after)
	}
	if status := listTodos(t, before.BoundAddress); status != http.StatusOK {
		t.Fatalf("old generation list status = %d", status)
	}
}

type failingSchedulerActivation struct {
	scheduleapp.Access
	cause error
}

func (s failingSchedulerActivation) Activate(context.Context, func() error) error { return s.cause }

func TestApplicationGenerationFailedAdmissionKeepsBothPublishedListeners(t *testing.T) {
	for _, name := range []string{"management precheck", "scheduler handoff"} {
		t.Run(name, func(t *testing.T) {
			directory := t.TempDir()
			configPath := filepath.Join(directory, "config.yaml")
			databasePath := filepath.Join(directory, "current.db")
			writeGenerationConfig(t, configPath, generationConfig(directory, 120, 1<<20, databasePath))
			coordinator, factory := newGenerationTestCoordinator(t, configPath)
			if err := coordinator.Start(t.Context()); err != nil {
				t.Fatalf("Start() error = %v", err)
			}
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := coordinator.Stop(ctx); err != nil {
					t.Errorf("Stop() error = %v", err)
				}
			})
			old := factory.currentGeneration()
			writeGenerationConfig(t, configPath, generationConfig(directory, 80, 1<<20, databasePath))
			snapshot, err := config.New(config.FileSource(configPath)).Load(t.Context())
			if err != nil {
				t.Fatalf("load candidate error = %v", err)
			}
			prepared, err := factory.Prepare(t.Context(), snapshot, old)
			if err != nil {
				t.Fatalf("Prepare() error = %v", err)
			}
			candidate := prepared.(*applicationGeneration)
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := candidate.Abort(ctx); err != nil {
					t.Errorf("Abort() error = %v", err)
				}
			})
			savedManagementRoute := candidate.managementRoute
			schedulerErr := errors.New("scheduler candidate could not open admission")
			if name == "management precheck" {
				candidate.managementRoute = nil
			} else {
				candidate.scheduler.output = failingSchedulerActivation{Access: candidate.scheduler.output, cause: schedulerErr}
			}
			_, err = candidate.Commit(t.Context(), old)
			candidate.managementRoute = savedManagementRoute
			if err == nil || name == "scheduler handoff" && !errors.Is(err, schedulerErr) {
				t.Fatalf("Commit() error = %v", err)
			}
			if err := candidate.Abort(t.Context()); err != nil {
				t.Fatalf("Abort() error = %v", err)
			}
			if factory.currentGeneration() != old || !coordinator.Diagnostics().Ready || factory.databasePool.remaining() != 1 {
				t.Fatalf("rollback changed current generation or retained candidate resource: %#v", coordinator.Diagnostics())
			}
			if status := listTodos(t, old.BoundAddress()); status != http.StatusOK {
				t.Fatalf("old business listener status = %d", status)
			}
			management := doJSON(t, old.managementRoute.Snapshot().BoundAddress, http.MethodGet, "/build", "", "", "")
			if management.code != http.StatusOK {
				t.Fatalf("old management listener status = %d, body = %s", management.code, management.body)
			}
		})
	}
}

func TestApplicationGenerationPinsOldDatabaseUntilRetire(t *testing.T) {
	directory := t.TempDir()
	firstDatabase := filepath.Join(directory, "first.db")
	secondDatabase := filepath.Join(directory, "second.db")
	configPath := filepath.Join(directory, "config.yaml")
	writeGenerationConfig(t, configPath, generationConfig(directory, 120, 1<<20, firstDatabase))
	prepareTodoSchema(t, firstDatabase)
	manager, err := kernellogging.New(logger.Noop())
	if err != nil {
		t.Fatalf("logging.New() error = %v", err)
	}
	factory, err := newApplicationGenerationFactory(manager, "test", clock.System())
	if err != nil {
		t.Fatalf("newApplicationGenerationFactory() error = %v", err)
	}
	loader := config.New(config.FileSource(configPath))
	firstSnapshot, err := loader.Load(t.Context())
	if err != nil {
		t.Fatalf("Load(first) error = %v", err)
	}
	firstPrepared, err := factory.Prepare(t.Context(), firstSnapshot, nil)
	if err != nil {
		t.Fatalf("Prepare(first) error = %v", err)
	}
	first := firstPrepared.(*applicationGeneration)
	firstActive, err := first.Commit(t.Context(), nil)
	if err != nil {
		t.Fatalf("Commit(first) error = %v", err)
	}
	// 已由旧代接收的连接在切换后仍使用原来的 handler、策略与数据库租约。
	oldClient := &http.Client{Transport: &http.Transport{MaxConnsPerHost: 1}, Timeout: 5 * time.Second}
	t.Cleanup(oldClient.CloseIdleConnections)
	if status, _ := requestGenerationTodo(t, oldClient, first.BoundAddress(), http.MethodPost, "old database"); status != http.StatusCreated {
		t.Fatalf("Create(first) status = %d, want 201", status)
	}

	prepareTodoSchema(t, secondDatabase)
	writeGenerationConfig(t, configPath, generationConfig(directory, 5, 1<<20, secondDatabase))
	secondSnapshot, err := loader.Load(t.Context())
	if err != nil {
		t.Fatalf("Load(second) error = %v", err)
	}
	secondPrepared, err := factory.Prepare(t.Context(), secondSnapshot, firstActive)
	if err != nil {
		t.Fatalf("Prepare(second) error = %v", err)
	}
	second := secondPrepared.(*applicationGeneration)
	secondActive, err := second.Commit(t.Context(), firstActive)
	if err != nil {
		t.Fatalf("Commit(second) error = %v", err)
	}
	newClient := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 5 * time.Second}
	if status, _ := requestGenerationTodo(t, oldClient, first.BoundAddress(), http.MethodPost, "1234567890"); status != http.StatusCreated {
		t.Fatalf("old-generation request status = %d, want 201", status)
	}
	if status, _ := requestGenerationTodo(t, newClient, second.BoundAddress(), http.MethodPost, "1234567890"); status != http.StatusBadRequest {
		t.Fatalf("new-generation request status = %d, want 400", status)
	}
	if status, total := requestGenerationTodo(t, oldClient, first.BoundAddress(), http.MethodGet, ""); status != http.StatusOK || total != 2 {
		t.Fatalf("List(first) status = %d total = %d, want 200 and 2", status, total)
	}
	if status, total := requestGenerationTodo(t, newClient, second.BoundAddress(), http.MethodGet, ""); status != http.StatusOK || total != 0 {
		t.Fatalf("List(second) status = %d total = %d, want 200 and 0", status, total)
	}
	oldClient.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := first.Retire(ctx); err != nil {
		t.Fatalf("Retire(first) error = %v", err)
	}
	if err := secondActive.Stop(ctx); err != nil {
		t.Fatalf("Stop(second) error = %v", err)
	}
	if err := factory.Stop(ctx); err != nil {
		t.Fatalf("factory.Stop() error = %v", err)
	}
}

func TestApplicationGenerationReusesUnchangedTypedResources(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.yaml")
	writeGenerationConfig(t, configPath, generationConfig(directory, 120, 1<<20, filepath.Join(directory, "todo.db")))
	prepareTodoSchema(t, filepath.Join(directory, "todo.db"))
	manager, err := kernellogging.New(logger.Noop())
	if err != nil {
		t.Fatalf("logging.New() error = %v", err)
	}
	factory, err := newApplicationGenerationFactory(manager, "test", clock.System())
	if err != nil {
		t.Fatalf("newApplicationGenerationFactory() error = %v", err)
	}
	loader := config.New(config.FileSource(configPath))
	firstSnapshot, err := loader.Load(t.Context())
	if err != nil {
		t.Fatalf("Load(first) error = %v", err)
	}
	firstPrepared, err := factory.Prepare(t.Context(), firstSnapshot, nil)
	if err != nil {
		t.Fatalf("Prepare(first) error = %v", err)
	}
	first := firstPrepared.(*applicationGeneration)
	firstActive, err := first.Commit(t.Context(), nil)
	if err != nil {
		t.Fatalf("Commit(first) error = %v", err)
	}

	writeGenerationConfig(t, configPath, generationConfig(directory, 80, 1<<20, filepath.Join(directory, "todo.db")))
	secondSnapshot, err := loader.Load(t.Context())
	if err != nil {
		t.Fatalf("Load(second) error = %v", err)
	}
	secondPrepared, err := factory.Prepare(t.Context(), secondSnapshot, firstActive)
	if err != nil {
		t.Fatalf("Prepare(second) error = %v", err)
	}
	second := secondPrepared.(*applicationGeneration)
	if first.logger.entry != second.logger.entry || first.database.entry != second.database.entry ||
		first.cache.entry != second.cache.entry || first.i18n.entry != second.i18n.entry || first.storage.entry != second.storage.entry {
		t.Fatal("Todo-only candidate rebuilt an unchanged typed resource")
	}
	secondActive, err := second.Commit(t.Context(), firstActive)
	if err != nil {
		t.Fatalf("Commit(second) error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := first.Retire(ctx); err != nil {
		t.Fatalf("Retire(first) error = %v", err)
	}
	if err := secondActive.Stop(ctx); err != nil {
		t.Fatalf("Stop(second) error = %v", err)
	}
	if err := factory.Stop(ctx); err != nil {
		t.Fatalf("factory.Stop() error = %v", err)
	}
}

func TestEachConfigurationSectionCreatesOneCompleteGeneration(t *testing.T) {
	tests := []struct {
		section string
		update  func(*testing.T, string, string) string
	}{
		{section: "logger", update: replaceConfig("level: info", "level: debug")},
		{section: "database", update: func(t *testing.T, directory, payload string) string {
			target := filepath.Join(directory, "next.db")
			prepareTodoSchema(t, target)
			return strings.Replace(payload, filepath.ToSlash(filepath.Join(directory, "todo.db")), filepath.ToSlash(target), 1)
		}},
		{section: "cache", update: replaceConfig("tagPrefix: generation-a", "tagPrefix: generation-b")},
		{section: "i18n", update: replaceConfig("defaultLanguage: zh-CN", "defaultLanguage: en-US")},
		{section: "storage", update: func(_ *testing.T, directory, payload string) string {
			return strings.Replace(payload, filepath.ToSlash(filepath.Join(directory, "storage")), filepath.ToSlash(filepath.Join(directory, "storage-next")), 1)
		}},
		{section: "scheduler", update: replaceConfig("maxConcurrency: 32", "maxConcurrency: 31")},
		{section: "messaging", update: replaceConfig("publishConfirmTimeout: 5s", "publishConfirmTimeout: 4s")},
		{section: "http", update: replaceConfig("maxHeaderBytes: 1048576", "maxHeaderBytes: 2097152")},
		{section: "todo", update: replaceConfig("titleMaxRunes: 120", "titleMaxRunes: 80")},
	}
	for _, test := range tests {
		t.Run(test.section, func(t *testing.T) {
			directory := t.TempDir()
			configPath := filepath.Join(directory, "config.yaml")
			payload := generationConfig(directory, 120, 1<<20, filepath.Join(directory, "todo.db"))
			writeGenerationConfig(t, configPath, payload)
			coordinator, _ := newGenerationTestCoordinator(t, configPath)
			if err := coordinator.Start(t.Context()); err != nil {
				t.Fatalf("Start() error = %v", err)
			}
			writeGenerationConfig(t, configPath, test.update(t, directory, payload))
			result, err := coordinator.Reload(t.Context())
			if err != nil {
				t.Fatalf("Reload(%s) error = %v", test.section, err)
			}
			if !result.Applied || fmt.Sprint(result.ChangedSections) != fmt.Sprint([]string{test.section}) {
				t.Fatalf("Reload(%s) result = %#v", test.section, result)
			}
			if status := listTodos(t, coordinator.Diagnostics().BoundAddress); status != http.StatusOK {
				t.Fatalf("list after %s reload status = %d", test.section, status)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := coordinator.Stop(ctx); err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
		})
	}
}

func TestApplicationGenerationAddressChangeAndBindFailure(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.yaml")
	payload := generationConfig(directory, 120, 1<<20, filepath.Join(directory, "todo.db"))
	writeGenerationConfig(t, configPath, payload)
	coordinator, _ := newGenerationTestCoordinator(t, configPath)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = coordinator.Stop(ctx)
	}()
	oldAddress := coordinator.Diagnostics().BoundAddress

	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve address: %v", err)
	}
	blockedAddress := reserved.Addr().String()
	blocked := strings.Replace(payload, "127.0.0.1:0", blockedAddress, 1)
	writeGenerationConfig(t, configPath, blocked)
	result, err := coordinator.Reload(t.Context())
	if err == nil || result.Applied {
		t.Fatalf("Reload(blocked address) = %#v, %v", result, err)
	}
	if status := listTodos(t, oldAddress); status != http.StatusOK {
		t.Fatalf("old address after bind rejection status = %d", status)
	}
	_ = reserved.Close()

	writeGenerationConfig(t, configPath, blocked)
	result, err = coordinator.Reload(t.Context())
	if err != nil || !result.Applied {
		t.Fatalf("Reload(new address) = %#v, %v", result, err)
	}
	newAddress := coordinator.Diagnostics().BoundAddress
	if newAddress != blockedAddress || newAddress == oldAddress {
		t.Fatalf("new address = %s, old = %s, configured = %s", newAddress, oldAddress, blockedAddress)
	}
	if status := listTodos(t, newAddress); status != http.StatusOK {
		t.Fatalf("new address status = %d", status)
	}
}

func TestApplicationGenerationWatcherRecoversAfterRejectedCandidate(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.yaml")
	payload := generationConfig(directory, 120, 1<<20, filepath.Join(directory, "todo.db"))
	writeGenerationConfig(t, configPath, payload)
	coordinator, _ := newGenerationTestCoordinator(t, configPath)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	watchCtx, cancelWatch := context.WithCancel(context.Background())
	ready := make(chan struct{})
	reloadErrors := make(chan error, 4)
	watchDone := make(chan error, 1)
	go func() {
		watchDone <- coordinator.Watch(watchCtx, func(err error) { reloadErrors <- err }, ready)
	}()
	select {
	case <-ready:
	case <-time.After(2 * time.Second):
		t.Fatal("watcher did not become ready")
	}
	writeGenerationConfig(t, configPath, "logger: [invalid\n")
	select {
	case err := <-reloadErrors:
		if err == nil {
			t.Fatal("rejected candidate error = nil")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("watcher did not report invalid candidate")
	}
	writeGenerationConfig(t, configPath, strings.Replace(payload, "titleMaxRunes: 120", "titleMaxRunes: 80", 1))
	deadline := time.Now().Add(3 * time.Second)
	for coordinator.Diagnostics().CurrentGeneration != 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if diagnostics := coordinator.Diagnostics(); diagnostics.CurrentGeneration != 2 || !diagnostics.Ready {
		t.Fatalf("watcher did not recover: %#v", diagnostics)
	}
	cancelWatch()
	if err := <-watchDone; err != nil {
		t.Fatalf("Watch() error = %v", err)
	}
	ctx, cancelStop := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelStop()
	if err := coordinator.Stop(ctx); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
}

func TestServiceRuntimeReloadsInSameProcessAndStopsGracefully(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.yaml")
	payload := generationConfig(directory, 120, 1<<20, filepath.Join(directory, "todo.db"))
	writeGenerationConfig(t, configPath, payload)
	prepareTodoSchema(t, filepath.Join(directory, "todo.db"))
	manager, err := kernellogging.New(logger.Noop())
	if err != nil {
		t.Fatalf("logging.New() error = %v", err)
	}
	application, err := New(Config{
		Name: "go-scaffold-template", Description: "runtime acceptance",
		ConfigPath: configPath, EnvironmentPrefix: "GO_SCAFFOLD_RELOAD_ACCEPTANCE_", Logging: manager, Clock: clock.System(),
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	runtime, err := application.newServiceRuntime()
	if err != nil {
		t.Fatalf("newServiceRuntime() error = %v", err)
	}
	runCtx, cancelRun := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- runtime.supervisor.Run(runCtx) }()
	select {
	case <-runtime.supervisor.Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("service runtime did not become ready")
	}
	initial := runtime.coordinator.Diagnostics()
	if status := createTodo(t, initial.BoundAddress, strings.Repeat("x", 100)); status != http.StatusCreated {
		t.Fatalf("initial create status = %d", status)
	}
	writeGenerationConfig(t, configPath, strings.Replace(payload, "titleMaxRunes: 120", "titleMaxRunes: 80", 1))
	deadline := time.Now().Add(5 * time.Second)
	for runtime.coordinator.Diagnostics().CurrentGeneration != 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	after := runtime.coordinator.Diagnostics()
	if after.CurrentGeneration != 2 || after.BoundAddress != initial.BoundAddress {
		t.Fatalf("runtime reload diagnostics: before=%#v after=%#v", initial, after)
	}
	if status := createTodo(t, after.BoundAddress, strings.Repeat("x", 100)); status != http.StatusBadRequest {
		t.Fatalf("reloaded create status = %d", status)
	}
	cancelRun()
	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("service runtime Run() error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("service runtime did not stop gracefully")
	}
}

func TestServiceRuntimeSeparatesBusinessAndManagementSurfaces(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.yaml")
	databasePath := filepath.Join(directory, "todo.db")
	writeGenerationConfig(t, configPath, generationConfig(directory, 120, 1<<20, databasePath))
	prepareTodoSchema(t, databasePath)
	manager, err := kernellogging.New(logger.Noop())
	if err != nil {
		t.Fatal(err)
	}
	application, err := New(Config{Name: "go-scaffold-template", Description: "management acceptance", ConfigPath: configPath, EnvironmentPrefix: "GO_SCAFFOLD_OPS_ACCEPTANCE_", Logging: manager, Clock: clock.System()})
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := application.newServiceRuntime()
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runtime.supervisor.Run(runCtx) }()
	select {
	case <-runtime.supervisor.Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("service runtime did not become ready")
	}
	current := runtime.factory.currentGeneration()
	if current == nil {
		t.Fatal("current generation is nil")
	}
	businessAddress := current.BoundAddress()
	managementAddress := current.managementRoute.BoundAddress().String()
	if status := listTodos(t, businessAddress); status != http.StatusOK {
		t.Fatalf("business list status = %d", status)
	}
	for _, test := range []struct {
		address, path string
		want          int
	}{
		{businessAddress, "/readyz", http.StatusNotFound},
		{managementAddress, "/startupz", http.StatusOK},
		{managementAddress, "/livez", http.StatusOK},
		{managementAddress, "/readyz", http.StatusOK},
		{managementAddress, "/diagnostics", http.StatusOK},
		{managementAddress, "/build", http.StatusOK},
		{managementAddress, "/metrics", http.StatusOK},
		{managementAddress, "/debug/pprof/", http.StatusNotFound},
	} {
		response, requestErr := http.Get("http://" + test.address + test.path)
		if requestErr != nil {
			t.Fatalf("GET %s error = %v", test.path, requestErr)
		}
		response.Body.Close()
		if response.StatusCode != test.want {
			t.Fatalf("GET %s status = %d, want %d", test.path, response.StatusCode, test.want)
		}
	}
	diagnosticsResponse, err := http.Get("http://" + managementAddress + "/diagnostics")
	if err != nil {
		t.Fatal(err)
	}
	diagnosticsPayload, _ := io.ReadAll(diagnosticsResponse.Body)
	diagnosticsResponse.Body.Close()
	if strings.Contains(string(diagnosticsPayload), databasePath) || strings.Contains(string(diagnosticsPayload), configPath) {
		t.Fatalf("diagnostics leaked local paths: %s", diagnosticsPayload)
	}
	metricsResponse, err := http.Get("http://" + managementAddress + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	metricsPayload, _ := io.ReadAll(metricsResponse.Body)
	metricsResponse.Body.Close()
	if !bytes.Contains(metricsPayload, []byte(`operation="listTodos"`)) {
		t.Fatalf("metrics missing stable operation: %s", metricsPayload)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("service stop error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("service did not stop")
	}
}

func newGenerationTestCoordinator(t *testing.T, configPath string) (*consoleGenerationCoordinator, *applicationGenerationFactory) {
	t.Helper()
	snapshot, err := config.New(config.FileSource(configPath)).Load(t.Context())
	if err != nil {
		t.Fatalf("load generation test config: %v", err)
	}
	databaseConfig, err := databaseapp.Decode(snapshot)
	if err != nil {
		t.Fatalf("decode generation test database config: %v", err)
	}
	prepareTodoSchema(t, databaseConfig.DSN)
	manager, err := kernellogging.New(logger.Noop())
	if err != nil {
		t.Fatalf("logging.New() error = %v", err)
	}
	factory, err := newApplicationGenerationFactory(manager, "test", clock.System())
	if err != nil {
		t.Fatalf("newApplicationGenerationFactory() error = %v", err)
	}
	bindings, err := kernelcomposition.ConfigurationBindings(applicationOwnedConfigurationBindings(testApplicationFeatures(t))...)
	if err != nil {
		t.Fatalf("ConfigurationBindings() error = %v", err)
	}
	coordinator, err := newConsoleGenerationCoordinator(
		config.New(config.FileSource(configPath)), bindings, factory,
		kernel.Options{Logging: manager, ReloadTimeout: 5 * time.Second, Debounce: 10 * time.Millisecond},
	)
	if err != nil {
		t.Fatalf("NewGenerationCoordinator() error = %v", err)
	}
	return coordinator, factory
}

func assertMetricCount(t *testing.T, factory *applicationGenerationFactory, operation string, count int) {
	t.Helper()
	generation := factory.currentGeneration()
	if generation == nil || generation.managementRoute == nil || generation.managementRoute.BoundAddress() == nil {
		t.Fatal("management route is unavailable")
	}
	response, err := http.Get("http://" + generation.managementRoute.BoundAddress().String() + "/metrics")
	if err != nil {
		t.Fatalf("get metrics: %v", err)
	}
	payload, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("read metrics: %v", errors.Join(readErr, closeErr))
	}
	wantCount := " " + strconv.Itoa(count)
	for _, line := range strings.Split(string(payload), "\n") {
		if strings.Contains(line, `operation="`+operation+`"`) && strings.Contains(line, `method="GET"`) &&
			strings.Contains(line, `status_class="2xx"`) && strings.Contains(line, `error_class="none"`) && strings.HasSuffix(line, wantCount) {
			return
		}
	}
	t.Fatalf("metrics missing operation %q count %d:\n%s", operation, count, payload)
}

func generationConfig(directory string, titleMax, maxHeaderBytes int, databasePath string) string {
	return fmt.Sprintf(`logger:
  environment: development
  level: info
database:
  driver: sqlite
  dsn: %q
cache:
  driver: disabled
  redis:
    tagPrefix: generation-a
i18n:
  defaultLanguage: zh-CN
  messageFiles: []
  missingBehavior: error
storage:
  driver: local
  local:
    basePath: %q
scheduler:
  enabled: false
  timezone: UTC
  maxConcurrency: 32
messaging:
  enabled: false
  publishConfirmTimeout: 5s
todo:
  titleMaxRunes: %d
  defaultListLimit: 20
  maxListLimit: 100
auth:
  mode: development-anonymous
  anonymousSubject: generation-a
  anonymousScopes: [management:read, todos:read, todos:write]
http:
  addr: 127.0.0.1:0
  maxHeaderBytes: %d
management:
  addr: 127.0.0.1:0
  maxInFlight: 16
observability:
  serviceName: generation-a
webui:
  hosting:
    enabled: false
`, filepath.ToSlash(databasePath), filepath.ToSlash(filepath.Join(directory, "storage")), titleMax, maxHeaderBytes)
}

func replaceConfig(oldValue, newValue string) func(*testing.T, string, string) string {
	return func(t *testing.T, _ string, payload string) string {
		t.Helper()
		updated := strings.Replace(payload, oldValue, newValue, 1)
		if updated == payload {
			t.Fatalf("config value %q was not found", oldValue)
		}
		return updated
	}
}

func prepareTodoSchema(t *testing.T, path string) {
	t.Helper()
	cfg := pkgdatabase.DefaultConfig()
	cfg.Driver = pkgdatabase.DriverSQLite
	cfg.DSN = filepath.ToSlash(path)
	for _, set := range []dbmigrate.Set{authmigration.Set(), iammigration.Set(), navigationmigration.Set(), organizationmigration.Set(), migrationbinding.Set()} {
		runner, err := dbmigrate.New(t.Context(), dbmigrate.Config{Database: cfg, LockTimeout: 5 * time.Second}, set)
		if err != nil {
			t.Fatalf("New migration runner(%s/%s) error = %v", path, set.Name, err)
		}
		if err := runner.Up(t.Context()); err != nil {
			_ = runner.Close()
			t.Fatalf("Migration up(%s/%s) error = %v", path, set.Name, err)
		}
		if err := runner.Close(); err != nil {
			t.Fatalf("Close migration runner(%s/%s) error = %v", path, set.Name, err)
		}
	}
}

func requestGenerationTodo(t *testing.T, client *http.Client, address, method, title string) (int, int64) {
	t.Helper()
	var body io.Reader
	if method == http.MethodPost {
		payload, err := json.Marshal(map[string]string{"title": title})
		if err != nil {
			t.Fatalf("marshal Todo title: %v", err)
		}
		body = bytes.NewReader(payload)
	}
	request, err := http.NewRequestWithContext(t.Context(), method, "http://"+address+"/api/v1/todos", body)
	if err != nil {
		t.Fatalf("create Todo request: %v", err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("execute Todo request: %v", err)
	}
	defer func() {
		if err := response.Body.Close(); err != nil {
			t.Errorf("close Todo response: %v", err)
		}
	}()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read Todo response: %v", err)
	}
	var list struct {
		Total int64 `json:"total"`
	}
	if method == http.MethodGet && response.StatusCode == http.StatusOK {
		if err := json.Unmarshal(payload, &list); err != nil {
			t.Fatalf("decode Todo list: %v", err)
		}
	}
	return response.StatusCode, list.Total
}

func writeGenerationConfig(t *testing.T, path, payload string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func createTodo(t *testing.T, address, title string) int {
	t.Helper()
	payload, _ := json.Marshal(map[string]string{"title": title})
	request, err := http.NewRequest(http.MethodPost, "http://"+address+"/api/v1/todos", bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	return doGenerationRequest(t, request)
}

func listTodos(t *testing.T, address string) int {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, "http://"+address+"/api/v1/todos", nil)
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	return doGenerationRequest(t, request)
}

func listTodosWithHeader(t *testing.T, address, value string) int {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, "http://"+address+"/api/v1/todos", nil)
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	request.Header.Set("X-Reload-Acceptance", value)
	return doGenerationRequest(t, request)
}

func doGenerationRequest(t *testing.T, request *http.Request) int {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 2 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("HTTP request error = %v", err)
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)
	return response.StatusCode
}

func TestGenerationHostingModeServesWebUIAssets(t *testing.T) {
	directory := t.TempDir()
	webUIDir := filepath.Join(directory, "dist")
	if err := os.MkdirAll(webUIDir, 0o755); err != nil {
		t.Fatalf("mkdir webui dist: %v", err)
	}
	indexHTML := "<!doctype html><html><body id=\"hosting-root\"></body></html>"
	if err := os.WriteFile(filepath.Join(webUIDir, "index.html"), []byte(indexHTML), 0o644); err != nil {
		t.Fatalf("write hosted index.html: %v", err)
	}
	configPath := filepath.Join(directory, "config.yaml")
	payload := strings.Replace(
		generationConfig(directory, 120, 1<<20, filepath.Join(directory, "hosting.db")),
		"webui:\n  hosting:\n    enabled: false",
		"webui:\n  hosting:\n    enabled: true\n    dir: "+filepath.ToSlash(webUIDir),
		1,
	)
	if payload == generationConfig(directory, 120, 1<<20, filepath.Join(directory, "hosting.db")) {
		t.Fatal("hosting section was not replaced in generation config")
	}
	writeGenerationConfig(t, configPath, payload)
	coordinator, _ := newGenerationTestCoordinator(t, configPath)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := coordinator.Stop(ctx); err != nil {
			t.Errorf("Stop() error = %v", err)
		}
	})
	diagnostics := coordinator.Diagnostics()
	if !diagnostics.Ready || diagnostics.BoundAddress == "" {
		t.Fatalf("diagnostics = %#v", diagnostics)
	}
	address := diagnostics.BoundAddress
	rootResponse, err := http.Get("http://" + address + "/")
	if err != nil {
		t.Fatalf("GET / error = %v", err)
	}
	rootPayload, _ := io.ReadAll(rootResponse.Body)
	rootResponse.Body.Close()
	if rootResponse.StatusCode != http.StatusOK || !bytes.Contains(rootPayload, []byte("hosting-root")) {
		t.Fatalf("GET / = %d %q, want hosted SPA", rootResponse.StatusCode, rootPayload)
	}
	dashboardResponse, err := http.Get("http://" + address + "/dashboard")
	if err != nil {
		t.Fatalf("GET /dashboard error = %v", err)
	}
	dashboardPayload, _ := io.ReadAll(dashboardResponse.Body)
	dashboardResponse.Body.Close()
	if dashboardResponse.StatusCode != http.StatusOK || !bytes.Contains(dashboardPayload, []byte("hosting-root")) {
		t.Fatalf("GET /dashboard = %d, want SPA fallback", dashboardResponse.StatusCode)
	}
	if status := listTodos(t, address); status != http.StatusOK {
		t.Fatalf("GET /api/v1/todos status = %d, want 200", status)
	}
	manifestResponse, err := http.Get("http://" + address + webuiHTTPPrefix + "/manifest")
	if err != nil {
		t.Fatalf("GET %s error = %v", webuiHTTPPrefix+"/manifest", err)
	}
	manifestPayload, _ := io.ReadAll(manifestResponse.Body)
	manifestResponse.Body.Close()
	if manifestResponse.StatusCode != http.StatusOK || !bytes.Contains(manifestPayload, []byte(`"catalogRevision"`)) {
		t.Fatalf("GET %s = %d %q, want manifest JSON", webuiHTTPPrefix+"/manifest", manifestResponse.StatusCode, manifestPayload)
	}
	buildResponse, err := http.Get("http://" + address + "/management/build")
	if err != nil {
		t.Fatalf("GET /management/build error = %v", err)
	}
	buildPayload, _ := io.ReadAll(buildResponse.Body)
	buildResponse.Body.Close()
	if buildResponse.StatusCode != http.StatusOK || !bytes.Contains(buildPayload, []byte(`"version"`)) {
		t.Fatalf("GET /management/build = %d %q, want management facade JSON", buildResponse.StatusCode, buildPayload)
	}
	managementResponse, err := http.Get("http://" + address + "/management/readyz")
	if err != nil {
		t.Fatalf("GET /management/readyz error = %v", err)
	}
	managementPayload, _ := io.ReadAll(managementResponse.Body)
	managementResponse.Body.Close()
	// facade 复用真实 probe：测试 harness 中 readiness 可能未能通过（503 fail），
	// 两者都是真实 JSON 结果且绝不回退 SPA HTML。
	if (managementResponse.StatusCode != http.StatusOK && managementResponse.StatusCode != http.StatusServiceUnavailable) || !bytes.Contains(managementPayload, []byte(`"status"`)) {
		t.Fatalf("GET /management/readyz = %d %q, want management probe JSON（200/503）", managementResponse.StatusCode, managementPayload)
	}
	unknownManagementResponse, err := http.Get("http://" + address + "/management/nope")
	if err != nil {
		t.Fatalf("GET /management/nope error = %v", err)
	}
	unknownManagementPayload, _ := io.ReadAll(unknownManagementResponse.Body)
	unknownManagementResponse.Body.Close()
	if unknownManagementResponse.StatusCode != http.StatusNotFound || bytes.Contains(unknownManagementPayload, []byte("hosting-root")) {
		t.Fatalf("GET /management/nope = %d, must stay JSON 404 and not fall back to SPA", unknownManagementResponse.StatusCode)
	}
}

func TestGenerationHostingProductionFailsFastOnMissingAssets(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.yaml")
	payload := strings.Replace(
		generationConfig(directory, 120, 1<<20, filepath.Join(directory, "production.db")),
		"logger:\n  environment: development",
		"logger:\n  environment: production",
		1,
	)
	// production 环境要求 JWT auth 模式；本测试不访问真实 JWKS，只验证托管目录 fail-fast。
	payload = strings.Replace(payload, "auth:\n  mode: development-anonymous", "auth:\n  mode: jwt\n  jwt:\n    issuer: https://issuer.example\n    audience: test-api\n    jwksURL: https://issuer.example/.well-known/jwks.json", 1)
	payload = strings.Replace(payload, "webui:\n  hosting:\n    enabled: false", "webui:\n  hosting:\n    enabled: true", 1)
	writeGenerationConfig(t, configPath, payload)
	coordinator, _ := newGenerationTestCoordinator(t, configPath)
	if err := coordinator.Start(t.Context()); err == nil {
		t.Fatal("Start() error = nil, want fail-fast on missing webui assets in production")
	} else if !strings.Contains(err.Error(), "webui hosting assets are unavailable") {
		t.Fatalf("Start() error = %v, want webui hosting asset guidance", err)
	}
}
