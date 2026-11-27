// Package idgen 把项目 ID Generator 作为 Fixed Direct App 组件声明。
package idgen

import (
	"github.com/rin721/go-scaffold-template/internal/kernel/app"
	pkgidgen "github.com/rin721/go-scaffold-template/pkg/idgen"
)

const ID app.ID = "idgen"

// Definition 将调用方选定的 ID 生成器声明为无生命周期的直接输出。
func Definition(generator pkgidgen.Generator) (app.Definition[pkgidgen.Generator], error) {
	return app.Value(ID, generator)
}
