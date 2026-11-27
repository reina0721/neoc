package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

const (
	manifestName    = "extension.json"
	manifestVersion = 1
)

var extensionID = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

// 必备性约束的是 Console 产品范围，贡献内容由各扩展自己的清单声明。
var requiredExtensions = [...]string{"auth", "iam", "migration", "navigation", "openapi", "ops", "organization", "settings"}

type extensionManifest struct {
	SchemaVersion int             `json:"schemaVersion"`
	ID            string          `json:"id"`
	Facets        extensionFacets `json:"facets"`
}

type extensionFacets struct {
	HTTP              string   `json:"http"`
	Configuration     bool     `json:"configuration"`
	Permissions       bool     `json:"permissions"`
	Migrations        bool     `json:"migrations"`
	WebUI             bool     `json:"webui"`
	DevelopmentGrants bool     `json:"developmentGrants"`
	I18n              bool     `json:"i18n"`
	CLI               bool     `json:"cli"`
	Runtime           []string `json:"runtime"`
}

func readManifests(root string) ([]extensionManifest, error) {
	directories, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("read Console modules directory: %w", err)
	}
	manifests := make([]extensionManifest, 0, len(directories))
	seen := make(map[string]struct{}, len(directories))
	for _, dir := range directories {
		if dir.Type()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("Console module entry %q must not be a symbolic link", dir.Name())
		}
		if !dir.IsDir() {
			continue
		}
		manifestPath := filepath.Join(root, dir.Name(), manifestName)
		file, err := os.Lstat(manifestPath)
		if errors.Is(err, fs.ErrNotExist) {
			// 仅保留源码的可选模块不参与装配。必备模块仍通过清单存在性校验。
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("stat console extension manifest %q: %w", manifestPath, err)
		}
		if !file.Mode().IsRegular() {
			return nil, fmt.Errorf("console extension manifest %q must be a regular file", manifestPath)
		}
		content, err := os.ReadFile(manifestPath)
		if err != nil {
			return nil, fmt.Errorf("read console extension manifest %q: %w", manifestPath, err)
		}
		manifest, err := parseManifest(dir.Name(), content)
		if err != nil {
			return nil, fmt.Errorf("console extension manifest %q: %w", manifestPath, err)
		}
		seen[manifest.ID] = struct{}{}
		manifests = append(manifests, manifest)
	}
	for _, id := range requiredExtensions {
		if _, present := seen[id]; !present {
			return nil, fmt.Errorf("missing required Console extension %q", id)
		}
	}
	return manifests, nil
}

func parseManifest(dir string, content []byte) (extensionManifest, error) {
	var manifest extensionManifest
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return extensionManifest{}, fmt.Errorf("decode extension manifest: %w", err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return extensionManifest{}, fmt.Errorf("extension manifest must contain a single JSON object")
	}
	if manifest.SchemaVersion != manifestVersion {
		return extensionManifest{}, fmt.Errorf("unsupported extension manifest version %d", manifest.SchemaVersion)
	}
	if !extensionID.MatchString(manifest.ID) || manifest.ID != dir {
		return extensionManifest{}, fmt.Errorf("extension id %q must be a valid name matching its directory %q", manifest.ID, dir)
	}
	facets := manifest.Facets
	switch facets.HTTP {
	case "", "binding/http", "binding/http/contract":
	default:
		return extensionManifest{}, fmt.Errorf("unsupported HTTP declaration path %q", facets.HTTP)
	}
	if rootBindsHTTP(manifest.ID) {
		if facets.HTTP == "" {
			return extensionManifest{}, fmt.Errorf("extension %q must declare the HTTP contract bound by Console", manifest.ID)
		}
	} else if facets.HTTP != "" && facets.Runtime == nil {
		return extensionManifest{}, fmt.Errorf("extension %q declares HTTP and must provide a runtime factory", manifest.ID)
	}
	if facets.HTTP == "" && !facets.Configuration && !facets.Permissions && !facets.Migrations && !facets.WebUI &&
		!facets.DevelopmentGrants && !facets.I18n && !facets.CLI && facets.Runtime == nil {
		return extensionManifest{}, fmt.Errorf("extension %q must declare at least one facet", manifest.ID)
	}
	if facets.DevelopmentGrants && !facets.Permissions {
		return extensionManifest{}, fmt.Errorf("extension %q must own permissions before granting them in development", manifest.ID)
	}
	seen := make(map[string]struct{}, len(facets.Runtime))
	for _, slot := range facets.Runtime {
		if _, supported := runtimeSlots[slot]; !supported {
			return extensionManifest{}, fmt.Errorf("unknown runtime dependency %q", slot)
		}
		if _, duplicate := seen[slot]; duplicate {
			return extensionManifest{}, fmt.Errorf("duplicate runtime dependency %q", slot)
		}
		seen[slot] = struct{}{}
	}
	return manifest, nil
}

// rootBindsHTTP 标记需要根装配跨模块依赖的现有 HTTP 入口。
func rootBindsHTTP(id string) bool {
	switch id {
	case "auth", "iam", "navigation", "organization":
		return true
	default:
		return false
	}
}
