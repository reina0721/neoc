// Package logging 为 Console 提供可在服务换代时切换输出的稳定日志入口。
package logging

import (
	"fmt"
	"sync"

	pkglogger "github.com/reina0721/neoc/pkg/logger"
)

// Manager 在进程基线和当前代的日志输出之间切换。
//
// 进程入口拥有基线输出，候选代持有配置化输出的引用。切换操作等待前一个
// 输出上的写入结束，拥有者随后可以安全地释放该引用。
type Manager struct {
	mu       sync.RWMutex
	baseline pkglogger.Logger
	current  pkglogger.Logger
	view     pkglogger.Logger
}

// New 创建使用必填基线 logger 的 Manager。
func New(baseline pkglogger.Logger) (*Manager, error) {
	if baseline == nil {
		return nil, fmt.Errorf("baseline logger is nil")
	}
	manager := &Manager{baseline: baseline, current: baseline}
	manager.view = &boundLogger{manager: manager}
	return manager, nil
}

// Logger 返回可长期注入的写入端口，派生的字段 Logger 随服务发布切换输出。
func (m *Manager) Logger() pkglogger.Logger {
	if m == nil {
		return nil
	}
	return m.view
}

// Replace 在服务提交时发布已经准备好的日志输出。
func (m *Manager) Replace(next pkglogger.Logger) {
	if next == nil {
		panic("cannot publish a nil logger")
	}
	m.mu.Lock()
	m.current = next
	m.mu.Unlock()
}

// Restore 把委托目标恢复为启动前基线 logger。
func (m *Manager) Restore() {
	m.mu.Lock()
	m.current = m.baseline
	m.mu.Unlock()
}

func (m *Manager) write(write func(pkglogger.Logger)) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	write(m.current)
}

type boundLogger struct {
	manager *Manager
	fields  []pkglogger.Field
}

func (l *boundLogger) Debug(message string, fields ...pkglogger.Field) {
	l.write(func(current pkglogger.Logger, merged []pkglogger.Field) { current.Debug(message, merged...) }, fields)
}

func (l *boundLogger) Info(message string, fields ...pkglogger.Field) {
	l.write(func(current pkglogger.Logger, merged []pkglogger.Field) { current.Info(message, merged...) }, fields)
}

func (l *boundLogger) Warn(message string, fields ...pkglogger.Field) {
	l.write(func(current pkglogger.Logger, merged []pkglogger.Field) { current.Warn(message, merged...) }, fields)
}

func (l *boundLogger) Error(message string, fields ...pkglogger.Field) {
	l.write(func(current pkglogger.Logger, merged []pkglogger.Field) { current.Error(message, merged...) }, fields)
}

func (l *boundLogger) With(fields ...pkglogger.Field) pkglogger.Logger {
	merged := make([]pkglogger.Field, 0, len(l.fields)+len(fields))
	merged = append(merged, l.fields...)
	merged = append(merged, fields...)
	return &boundLogger{manager: l.manager, fields: merged}
}

func (l *boundLogger) write(
	write func(pkglogger.Logger, []pkglogger.Field),
	fields []pkglogger.Field,
) {
	merged := make([]pkglogger.Field, 0, len(l.fields)+len(fields))
	merged = append(merged, l.fields...)
	merged = append(merged, fields...)
	l.manager.write(func(current pkglogger.Logger) { write(current, merged) })
}

var _ pkglogger.Logger = (*boundLogger)(nil)
