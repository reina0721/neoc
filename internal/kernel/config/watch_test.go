package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

func TestWatchFilesDebouncesChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("value: one\n"), 0o600); err != nil {
		t.Fatalf("write initial config: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	changes := make(chan struct{}, 2)
	ready := make(chan struct{})
	errors := make(chan error, 1)
	go func() {
		errors <- WatchFiles(ctx, []string{path}, 50*time.Millisecond, WatchCallbacks{
			OnReady:  func() { close(ready) },
			OnChange: func() { changes <- struct{}{} },
		})
	}()

	select {
	case <-ready:
	case err := <-errors:
		t.Fatalf("WatchFiles() returned before ready: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for watcher ready")
	}
	for _, value := range []string{"two", "three", "four"} {
		if err := os.WriteFile(path, []byte("value: "+value+"\n"), 0o600); err != nil {
			t.Fatalf("rewrite config: %v", err)
		}
	}

	select {
	case <-changes:
	case err := <-errors:
		t.Fatalf("WatchFiles() returned early: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for debounced change")
	}
	select {
	case <-changes:
		t.Fatal("WatchFiles() emitted more than one debounced change")
	case <-time.After(150 * time.Millisecond):
	}

	cancel()
	select {
	case err := <-errors:
		if err != nil {
			t.Fatalf("WatchFiles() shutdown error = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out stopping config watcher")
	}
}

func TestWatchFilesReportsReadyBeforeChangesAndSupportsRenameSave(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "config.yaml")
	if err := os.WriteFile(path, []byte("value: one\n"), 0o600); err != nil {
		t.Fatalf("write initial config: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := make(chan string, 2)
	done := make(chan error, 1)
	go func() {
		done <- WatchFiles(ctx, []string{path}, 20*time.Millisecond, WatchCallbacks{
			OnReady:  func() { events <- "ready" },
			OnChange: func() { events <- "change" },
		})
	}()

	select {
	case event := <-events:
		if event != "ready" {
			t.Fatalf("first event = %q, want ready", event)
		}
	case err := <-done:
		t.Fatalf("WatchFiles() returned before ready: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for watcher ready")
	}

	temporary := filepath.Join(directory, "config.yaml.next")
	if err := os.WriteFile(temporary, []byte("value: two\n"), 0o600); err != nil {
		t.Fatalf("write replacement config: %v", err)
	}
	if err := os.Rename(temporary, path); err != nil {
		t.Fatalf("rename replacement config: %v", err)
	}
	select {
	case event := <-events:
		if event != "change" {
			t.Fatalf("second event = %q, want change", event)
		}
	case err := <-done:
		t.Fatalf("WatchFiles() returned before change: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for rename-save change")
	}

	if err := os.Remove(path); err != nil {
		t.Fatalf("remove config: %v", err)
	}
	if err := os.WriteFile(path, []byte("value: three\n"), 0o600); err != nil {
		t.Fatalf("recreate config: %v", err)
	}
	select {
	case event := <-events:
		if event != "change" {
			t.Fatalf("third event = %q, want change", event)
		}
	case err := <-done:
		t.Fatalf("WatchFiles() returned before remove-create change: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for remove-create change")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("WatchFiles() shutdown error = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out stopping config watcher")
	}
}

func TestWatchFilesValidatesCallbacks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("value: one\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := WatchFiles(t.Context(), []string{path}, time.Millisecond, WatchCallbacks{}); err == nil {
		t.Fatal("WatchFiles(nil ready callback) error = nil")
	}
	if err := WatchFiles(t.Context(), []string{path}, time.Millisecond, WatchCallbacks{OnReady: func() {}}); err == nil {
		t.Fatal("WatchFiles(nil change callback) error = nil")
	}
}

func TestWatchFilesFailsWhenParentDirectoryCannotBeRegistered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "config.yaml")
	err := WatchFiles(t.Context(), []string{path}, time.Millisecond, WatchCallbacks{
		OnReady:  func() {},
		OnChange: func() {},
	})
	if err == nil {
		t.Fatal("WatchFiles(missing parent) error = nil")
	}
}

func TestWatchFilesPreservesAddAndCloseErrors(t *testing.T) {
	addErr := errors.New("add failed")
	closeErr := errors.New("close failed")
	backend := &fakeWatchBackend{
		events:   make(chan fsnotify.Event),
		errors:   make(chan error),
		addErr:   addErr,
		closeErr: closeErr,
	}
	err := watchFiles(t.Context(), []string{filepath.Join(t.TempDir(), "config.yaml")}, time.Millisecond, WatchCallbacks{
		OnReady: func() {}, OnChange: func() {},
	}, func() (watchBackend, error) { return backend, nil })
	if !errors.Is(err, addErr) || !errors.Is(err, closeErr) {
		t.Fatalf("watchFiles() error = %v, want add and close errors", err)
	}
}

func TestWatchReloadJoinsWatcherAndPreservesExitErrors(t *testing.T) {
	closeFailure := errors.New("close failed")
	watchFailure := errors.New("watch failed")
	for _, test := range []struct {
		name     string
		closeErr error
		watchErr error
		want     error
	}{
		{name: "正常取消"},
		{name: "关闭失败", closeErr: closeFailure, want: closeFailure},
		{name: "监听异常", watchErr: watchFailure, want: watchFailure},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			backend := &fakeWatchBackend{
				events:   make(chan fsnotify.Event),
				errors:   make(chan error, 1),
				closeErr: test.closeErr,
			}
			ready := make(chan struct{})
			done := make(chan error, 1)
			path := filepath.Join(t.TempDir(), "config.yaml")
			go func() {
				done <- watchReload(ctx, []string{path}, time.Millisecond, ReloadWatchCallbacks{
					Ready:         ready,
					Reload:        func(context.Context) error { return nil },
					OnReloadError: func(err error) { t.Errorf("重载不应失败：%v", err) },
				}, func() (watchBackend, error) { return backend, nil })
			}()
			select {
			case <-ready:
			case err := <-done:
				t.Fatalf("监听准备前结束：%v", err)
			case <-time.After(time.Second):
				t.Fatal("监听准备超时")
			}
			if test.watchErr != nil {
				backend.errors <- test.watchErr
			} else {
				cancel()
			}
			select {
			case err := <-done:
				if !errors.Is(err, test.want) {
					t.Fatalf("监听退出错误 = %v，期望 %v", err, test.want)
				}
			case <-time.After(time.Second):
				t.Fatal("等待监听完成超时")
			}
		})
	}
}

type fakeWatchBackend struct {
	events   chan fsnotify.Event
	errors   chan error
	addErr   error
	closeErr error
}

func (b *fakeWatchBackend) Add(string) error              { return b.addErr }
func (b *fakeWatchBackend) Events() <-chan fsnotify.Event { return b.events }
func (b *fakeWatchBackend) Errors() <-chan error          { return b.errors }
func (b *fakeWatchBackend) Close() error                  { return b.closeErr }
