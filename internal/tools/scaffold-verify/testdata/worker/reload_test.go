package worker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rin721/go-scaffold-template/components/reload"
	"github.com/rin721/go-scaffold-template/pkg/logger"
)

// 文件句柄模拟 Worker 持有的输出资源。重复关闭会由操作系统返回错误。
type outputFile struct {
	id   uint64
	path string
	file *os.File
}

func (g *outputFile) ID() uint64       { return g.id }
func (g *outputFile) Snapshot() string { return g.path }
func (g *outputFile) Commit(context.Context, reload.ActiveGeneration[string]) (reload.ActiveGeneration[string], error) {
	return g, nil
}
func (g *outputFile) Abort(context.Context) error  { return g.file.Close() }
func (g *outputFile) Retire(context.Context) error { return g.file.Close() }
func (g *outputFile) Stop(context.Context) error   { return g.file.Close() }

type outputFactory struct{ opened []*outputFile }

func (f *outputFactory) Prepare(ctx context.Context, path string, previous reload.ActiveGeneration[string]) (reload.PreparedGeneration[string], error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	id := uint64(1)
	if previous != nil {
		id = previous.ID() + 1
	}
	generation := &outputFile{id: id, path: path, file: file}
	f.opened = append(f.opened, generation)
	return generation, nil
}

func TestWorkerReloadsOutput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "first.log")
	factory := new(outputFactory)
	coordinator, err := reload.New(reload.Options[string]{
		Load:    func(context.Context) (string, error) { return path, nil },
		Digest:  func(s string) string { return filepath.Base(s) },
		Factory: factory, Logger: logger.NewTestLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	jobs := make(chan func(context.Context) error, 1)
	host, err := newWorker(jobs, coordinator)
	if err != nil {
		t.Fatal(err)
	}
	stop := startWorker(t, host)
	writeJob := func(output *os.File, text string) {
		t.Helper()
		result := make(chan error, 1)
		jobs <- func(context.Context) error {
			_, err := fmt.Fprintln(output, text)
			result <- err
			return err
		}
		select {
		case err := <-result:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("输出任务未结束")
		}
	}
	first := factory.opened[0]
	path = filepath.Join(dir, "missing", "rejected.log")
	if _, err = coordinator.Reload(ctx); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("候选需要返回原始 I/O 错误，得到 %v", err)
	}
	if state := coordinator.Diagnostics(); !state.Ready || state.CurrentGeneration != first.ID() {
		t.Fatalf("旧代失去服务资格 %+v", state)
	}
	writeJob(first.file, "still serving")
	path = filepath.Join(dir, "second.log")
	result, err := coordinator.Reload(ctx)
	if err != nil || !result.Applied || result.CurrentGeneration != first.ID()+1 || len(factory.opened) != 2 {
		t.Fatalf("换代结果 %+v，错误 %v", result, err)
	}
	if _, err = fmt.Fprintln(first.file, "retired"); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("退役句柄应已关闭，得到 %v", err)
	}
	second := factory.opened[1]
	writeJob(second.file, "serving")
	stop()
	if err = coordinator.Stop(ctx); err != nil {
		t.Fatalf("再次停止重复关闭了文件 %v", err)
	}
	if _, err = fmt.Fprintln(second.file, "stopped"); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("已停止句柄应已关闭，得到 %v", err)
	}
}
