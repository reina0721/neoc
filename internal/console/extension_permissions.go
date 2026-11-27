package console

import (
	"fmt"

	"github.com/rin721/go-scaffold-template/internal/console/wiring"
	"github.com/rin721/go-scaffold-template/internal/permission"
)

func applicationPermissions(registrations []wiring.PermissionRegistration) (permission.Catalog, []string, error) {
	var definitions []permission.Definition
	for _, registration := range registrations {
		for _, definition := range registration.Definitions {
			if definition.OwnerModuleID != registration.Owner {
				return permission.Catalog{}, nil, fmt.Errorf("extension %q declares permission %q with owner %q", registration.Owner, definition.Key, definition.OwnerModuleID)
			}
		}
		definitions = append(definitions, registration.Definitions...)
	}
	catalog, err := permission.BuildCatalog(definitions...)
	if err != nil {
		return permission.Catalog{}, nil, err
	}
	var grants []string
	for _, registration := range registrations {
		for _, key := range registration.DevelopmentGrants {
			definition, exists := catalog.Lookup(permission.Key(key))
			if !exists || definition.OwnerModuleID != registration.Owner {
				return permission.Catalog{}, nil, fmt.Errorf("extension %q does not own development grant %q", registration.Owner, key)
			}
		}
		grants = append(grants, registration.DevelopmentGrants...)
	}
	return catalog, grants, nil
}
