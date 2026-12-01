package app

import (
	"errors"
)

var (
	// ErrNilContext 标识调用方传入了 nil Context。
	ErrNilContext = errors.New("component context is nil")
	// ErrStopped 标识组件租约已经永久停止。
	ErrStopped = errors.New("component access is stopped")
)
