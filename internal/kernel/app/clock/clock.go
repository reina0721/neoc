// Package clock 把项目 Clock 作为 Fixed Direct App 组件声明。
package clock

import (
	"github.com/rin721/go-scaffold-template/internal/kernel/app"
	pkgclock "github.com/rin721/go-scaffold-template/pkg/clock"
)

const ID app.ID = "clock"

// Definition 将应用选定的时钟声明为无生命周期的直接输出。
func Definition(currentClock pkgclock.Clock) (app.Definition[pkgclock.Clock], error) {
	return app.Value(ID, currentClock)
}
