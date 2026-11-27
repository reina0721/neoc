package composition

import (
	"github.com/rin721/go-scaffold-template/internal/kernel/config"
	"github.com/rin721/go-scaffold-template/internal/module/migration"
	"github.com/rin721/go-scaffold-template/internal/module/todo"
	todoconfig "github.com/rin721/go-scaffold-template/internal/module/todo/binding/config"
	todohttp "github.com/rin721/go-scaffold-template/internal/module/todo/binding/http"
	todomigration "github.com/rin721/go-scaffold-template/internal/module/todo/binding/migration"
	todopermission "github.com/rin721/go-scaffold-template/internal/module/todo/binding/permission"
)

func todoFeature() applicationFeature {
	return applicationFeature{
		id:            todo.ID,
		configuration: []config.Binding{todoconfig.Binding()},
		permissions:   todopermission.Definitions(),
		// 开发示例显式授予这两项权限，新增权限声明不会自动获授。
		developmentGrants: []string{todopermission.Read, todopermission.Write},
		migrations: []migration.Registration{{
			ModuleID: todo.ID, Source: "internal/module/todo/binding/migration", Set: todomigration.Set(),
		}},
		http:    todohttp.HumaRegistration(nil),
		command: newTodoCLI,
		build:   newTodoRuntime,
	}
}
