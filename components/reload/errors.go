package reload

import (
	"errors"
	"fmt"
)

var (
	// ErrNilContext 表示调用缺少可取消的上下文。
	ErrNilContext = errors.New("generation context is nil")
	// ErrNotRunning 表示操作要求协调器已经启动。
	ErrNotRunning = errors.New("generation coordinator is not running")
	// ErrStopped 表示协调器已永久停止。
	ErrStopped = errors.New("generation coordinator is stopped")
	// ErrForceStopUnavailable 表示代际没有提供有损终止操作。
	ErrForceStopUnavailable = errors.New("generation force stop is unavailable")
)

// CommittedCleanupError 表示新代已发布，旧代尚未清理完成。
type CommittedCleanupError struct{ Err error }

func (e *CommittedCleanupError) Error() string {
	return fmt.Sprintf("application generation reload committed but cleanup failed: %v", e.Err)
}

func (e *CommittedCleanupError) Unwrap() error { return e.Err }

// CandidateCleanupError 表示协调器未能完成失败候选的撤回，旧代的就绪状态无法确认。
type CandidateCleanupError struct{ Err error }

func (e *CandidateCleanupError) Error() string {
	return fmt.Sprintf("application generation candidate cleanup failed: %v", e.Err)
}

func (e *CandidateCleanupError) Unwrap() error { return e.Err }

// GenerationOperationError 保留失败阶段、所有者和原始错误链。
// 日志只应输出这些结构化字段和错误类型，不直接输出可能含凭据的错误文本。
type GenerationOperationError struct {
	Phase      string
	Owner      string
	Generation uint64
	Err        error
}

func (e *GenerationOperationError) Error() string {
	if e == nil {
		return "application generation operation failed"
	}
	if e.Generation == 0 && e.Phase == "load" {
		return fmt.Sprintf("prepare application configuration: application generation load failed for %s: %v", e.Owner, e.Err)
	}
	if e.Generation == 0 {
		return fmt.Sprintf("application generation %s failed for %s: %v", e.Phase, e.Owner, e.Err)
	}
	return fmt.Sprintf("application generation %d %s failed for %s: %v", e.Generation, e.Phase, e.Owner, e.Err)
}

// Unwrap 保留 Load、Validate、Build、Ready、Commit 或 Retire 的原始错误链。
func (e *GenerationOperationError) Unwrap() error { return e.Err }
