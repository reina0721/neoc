package catalog

import (
	todohttp "github.com/rin721/go-scaffold-template/internal/module/todo/binding/http"
	"github.com/rin721/go-scaffold-template/internal/module/todo/model"
)

// Todo 标识 Todo 在此产品中的静态和运行接线。
const Todo FeatureID = model.ModuleID

func todo() Feature {
	return Feature{ID: Todo, HTTP: todohttp.Registration()}
}
