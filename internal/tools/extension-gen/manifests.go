package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/reina0721/neoc/internal/console/productpolicy"
	"github.com/reina0721/neoc/pkg/extension"
)

const (
	manifestName    = "extension.json"
	manifestVersion = 3
)

type extensionManifest struct {
	SchemaVersion  int             `json:"schemaVersion"`
	ID             string          `json:"id"`
	DefaultEnabled *bool           `json:"defaultEnabled"`
	DependsOn      []string        `json:"dependsOn"`
	ScheduleTasks  []string        `json:"scheduleTasks"`
	MessageRoutes  []string        `json:"messageRoutes"`
	Facets         extensionFacets `json:"facets"`
}

type extensionFacets struct {
	HTTP              string        `json:"http"`
	Configuration     *phaseFactory `json:"configuration"`
	Permissions       bool          `json:"permissions"`
	Migrations        bool          `json:"migrations"`
	WebUI             bool          `json:"webui"`
	DevelopmentGrants bool          `json:"developmentGrants"`
	I18n              bool          `json:"i18n"`
	CLI               *phaseFactory `json:"cli"`
	Runtime           *phaseFactory `json:"runtime"`
}

type phaseFactory struct {
	Binding  string            `json:"binding"`
	Factory  string            `json:"factory"`
	Inputs   []portReference   `json:"inputs"`
	Provides map[string]string `json:"provides"`

	resultType string
}

type portReference struct {
	Port      string `json:"port"`
	ForModule bool   `json:"forModule"`

	expand bool
}

func (manifest extensionManifest) factory(stage phase) *phaseFactory {
	switch stage {
	case configurationPhase:
		return manifest.Facets.Configuration
	case cliPhase:
		return manifest.Facets.CLI
	case runtimePhase:
		return manifest.Facets.Runtime
	default:
		panic("unknown assembly phase")
	}
}

func readManifests(root string) ([]extensionManifest, error) {
	directories, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("read Console modules directory: %w", err)
	}
	manifests := make([]extensionManifest, 0, len(directories))
	seen := make(map[string]bool, len(directories))
	for _, directory := range directories {
		if directory.Type()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("Console module entry %q must not be a symbolic link", directory.Name())
		}
		if !directory.IsDir() {
			continue
		}
		manifestPath := filepath.Join(root, directory.Name(), manifestName)
		file, err := os.Lstat(manifestPath)
		if errors.Is(err, fs.ErrNotExist) {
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
		manifest, err := parseManifest(directory.Name(), content)
		if err != nil {
			return nil, fmt.Errorf("console extension manifest %q: %w", manifestPath, err)
		}
		seen[manifest.ID] = true
		manifests = append(manifests, manifest)
	}
	for _, id := range productpolicy.Required() {
		if !seen[id] {
			return nil, fmt.Errorf("missing required Console extension %q", id)
		}
	}
	return manifests, nil
}

func parseManifest(directory string, content []byte) (extensionManifest, error) {
	var manifest extensionManifest
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return extensionManifest{}, fmt.Errorf("decode extension manifest: %w", err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err != nil {
			return extensionManifest{}, fmt.Errorf("extension manifest must contain a single JSON object: %w", err)
		}
		return extensionManifest{}, fmt.Errorf("extension manifest must contain a single JSON object")
	}
	if err := validateUniqueFields(json.NewDecoder(bytes.NewReader(content))); err != nil {
		return extensionManifest{}, fmt.Errorf("decode extension manifest: %w", err)
	}
	if manifest.SchemaVersion != manifestVersion {
		return extensionManifest{}, fmt.Errorf("unsupported extension manifest version %d", manifest.SchemaVersion)
	}
	if !extension.ValidID(extension.ID(manifest.ID)) || manifest.ID != directory {
		return extensionManifest{}, fmt.Errorf("extension id %q must be a valid name matching its directory %q", manifest.ID, directory)
	}
	if manifest.DefaultEnabled == nil {
		return extensionManifest{}, fmt.Errorf("extension %q must declare boolean defaultEnabled", manifest.ID)
	}
	facets := manifest.Facets
	switch facets.HTTP {
	case "", "binding/http", "binding/http/contract":
	default:
		return extensionManifest{}, fmt.Errorf("unsupported HTTP declaration path %q", facets.HTTP)
	}
	core := slices.Contains(productpolicy.Required(), manifest.ID)
	if core && facets.Runtime != nil {
		return extensionManifest{}, fmt.Errorf("required Console module %q has product-owned runtime wiring", manifest.ID)
	}
	if !core && facets.HTTP != "" && facets.Runtime == nil {
		return extensionManifest{}, fmt.Errorf("extension %q declares HTTP and must provide a runtime factory", manifest.ID)
	}
	if facets.HTTP == "" && facets.Configuration == nil && !facets.Permissions && !facets.Migrations && !facets.WebUI &&
		!facets.DevelopmentGrants && !facets.I18n && facets.CLI == nil && facets.Runtime == nil {
		return extensionManifest{}, fmt.Errorf("extension %q must declare at least one facet", manifest.ID)
	}
	if facets.DevelopmentGrants && !facets.Permissions {
		return extensionManifest{}, fmt.Errorf("extension %q must own permissions before granting them in development", manifest.ID)
	}
	if !core && (len(manifest.ScheduleTasks) > 0 || len(manifest.MessageRoutes) > 0) && facets.Runtime == nil {
		return extensionManifest{}, fmt.Errorf("extension %q declares background ownership without a runtime factory", manifest.ID)
	}
	for _, stage := range phases {
		if factory := manifest.factory(stage); factory != nil {
			if err := validateFactory(manifest.ID, stage, factory); err != nil {
				return extensionManifest{}, err
			}
		}
	}
	return manifest, nil
}

// validateUniqueFields 补齐 encoding/json 对重复对象键的默认覆盖行为。
// 调用前清单已经按目标结构严格解码，此处只核对对象键的唯一性。
func validateUniqueFields(decoder *json.Decoder) error {
	start, err := decoder.Token()
	if err != nil {
		return err
	}
	switch start {
	case json.Delim('{'):
		seen := make(map[string]bool)
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return err
			}
			normalized := strings.ToLower(key.(string))
			if seen[normalized] {
				return fmt.Errorf("duplicate manifest field %q", key)
			}
			seen[normalized] = true
			if err := validateUniqueFields(decoder); err != nil {
				return err
			}
		}
	case json.Delim('['):
		for decoder.More() {
			if err := validateUniqueFields(decoder); err != nil {
				return err
			}
		}
	default:
		return nil
	}
	_, err = decoder.Token()
	return err
}

func validateFactory(id string, stage phase, factory *phaseFactory) error {
	switch factory.Binding {
	case "binding/config", "binding/cli", "binding/console":
	default:
		return fmt.Errorf("extension %q phase %s has invalid binding %q", id, stage, factory.Binding)
	}
	if !exportedIdentifier(factory.Factory) {
		return fmt.Errorf("extension %q phase %s has invalid factory %q", id, stage, factory.Factory)
	}
	if factory.Inputs == nil {
		return fmt.Errorf("extension %q phase %s must declare inputs (use [] for a zero-argument factory)", id, stage)
	}
	for _, port := range providedPorts(factory) {
		field := factory.Provides[port]
		if !extension.ValidID(extension.ID(port)) || !exportedIdentifier(field) {
			return fmt.Errorf("extension %q phase %s provides invalid port %q from field %q", id, stage, port, field)
		}
	}
	seen := make(map[string]bool, len(factory.Inputs))
	for _, use := range factory.Inputs {
		kind, name, found := strings.Cut(use.Port, ".")
		valid := found && ((kind == "host" && exportedIdentifier(name)) || (kind == "port" && extension.ValidID(extension.ID(name))))
		if !valid || (use.ForModule && kind != "host") {
			return fmt.Errorf("extension %q phase %s requires invalid port reference %q", id, stage, use.Port)
		}
		if use.ForModule && stage == configurationPhase {
			return fmt.Errorf("extension %q phase %s port %q: forModule requires an error-returning factory stage", id, stage, use.Port)
		}
		if seen[use.Port] {
			return fmt.Errorf("extension %q phase %s repeats a port binding %q", id, stage, use.Port)
		}
		seen[use.Port] = true
	}
	return nil
}

func exportedIdentifier(value string) bool {
	return token.IsIdentifier(value) && ast.IsExported(value)
}
