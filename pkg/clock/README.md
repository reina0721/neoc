# clock

`pkg/clock` 提供系统时钟、固定测试时钟和稳定时间格式化。

应用装配选择 `Clock`，需要当前时间的组件通过构造函数显式接收它。

## 推荐入口

- `System()`：生产代码使用的系统时钟，内部调用标准库 `time.Now` 和 `time.Sleep`。
- `Fixed(now)`：测试或可重复流程使用的固定时钟，`Sleep` 不会阻塞。
- `RFC3339Millis(t)`：输出 UTC 毫秒精度时间文本，适合日志字段、快照摘要和测试断言。

## 基础使用示例

```go
package audit

import (
	"errors"
	"time"

	"github.com/rin721/go-scaffold-template/pkg/clock"
)

type Recorder struct {
	clock clock.Clock
}

func NewRecorder(currentClock clock.Clock) (*Recorder, error) {
	if currentClock == nil {
		return nil, errors.New("recorder clock is required")
	}
	return &Recorder{clock: currentClock}, nil
}

func (r *Recorder) Timestamp() string {
	return clock.RFC3339Millis(r.clock.Now())
}

func systemRecorder() (*Recorder, error) {
	return NewRecorder(clock.System())
}

func fixedRecorder() (*Recorder, error) {
	return NewRecorder(clock.Fixed(time.Date(2026, 8, 10, 1, 2, 3, 456_000_000, time.UTC)))
}
```

## 边界说明

- `Clock` 只抽象“当前时间”和“等待”，不负责定时任务调度、重试策略或生命周期管理。
- `Fixed` 适合测试确定性时间；生产代码不应把固定时钟作为隐藏全局默认值。
- 业务组件优先通过构造函数接收 `clock.Clock`，不要在业务函数内部直接调用 `time.Now()`，这样测试和配置重载流程才能稳定复现时间行为。

默认应用在进程装配入口显式选择 `clock.System()`。源码使用者可以在这一处选择另一个 `clock.Clock`，测试可以在创建应用时直接传入 `clock.Fixed(...)`。一次性命令通过 `Capabilities.Clock` 接收所选值，长期服务在构造各代时继续注入该值。时钟没有运行期配置或待释放资源。底层声明见 [Kernel App 组件开发](../../internal/kernel/app/README.md#fixed-direct-示例)。
