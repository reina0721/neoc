package console

import (
	"fmt"

	"github.com/rin721/go-scaffold-template/internal/module"
	"github.com/rin721/go-scaffold-template/internal/permission"
)

// extensionPermissions 在冻结产品权限前保留声明来源，用于核对归属与开发授权。
type extensionPermissions struct {
	owner             module.ID
	definitions       []permission.Definition
	developmentGrants []string
}

func applicationPermissions(registrations []extensionPermissions) (permission.Catalog, []string, error) {
	var definitions []permission.Definition
	for _, registration := range registrations {
		for _, definition := range registration.definitions {
			if definition.OwnerModuleID != registration.owner {
				return permission.Catalog{}, nil, fmt.Errorf("extension %q declares permission %q with owner %q", registration.owner, definition.Key, definition.OwnerModuleID)
			}
		}
		definitions = append(definitions, registration.definitions...)
	}
	catalog, err := permission.BuildCatalog(definitions...)
	if err != nil {
		return permission.Catalog{}, nil, err
	}
	var grants []string
	for _, registration := range registrations {
		for _, key := range registration.developmentGrants {
			definition, exists := catalog.Lookup(permission.Key(key))
			if !exists || definition.OwnerModuleID != registration.owner {
				return permission.Catalog{}, nil, fmt.Errorf("extension %q does not own development grant %q", registration.owner, key)
			}
		}
		grants = append(grants, registration.developmentGrants...)
	}
	return catalog, grants, nil
}
