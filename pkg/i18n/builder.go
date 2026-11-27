package i18n

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	goi18n "github.com/nicksnyder/go-i18n/v2/i18n"
	"go.yaml.in/yaml/v3"
	"golang.org/x/text/language"
)

func resolveConfig(cfg *Config) (resolvedConfig, error) {
	defaultLanguage := DefaultLanguage
	if cfg != nil && cfg.DefaultLanguage != "" {
		defaultLanguage = cfg.DefaultLanguage
	}

	defaultTag, err := language.Parse(defaultLanguage)
	if err != nil {
		return resolvedConfig{}, fmt.Errorf("parse default language %q: %w", defaultLanguage, err)
	}

	resolved := resolvedConfig{
		DefaultLanguage: defaultTag,
		MissingBehavior: DefaultMissingBehavior,
	}
	if cfg == nil {
		return resolved, nil
	}

	resolved.Catalog = cfg.Catalog
	resolved.MessageFiles = append([]string(nil), cfg.MessageFiles...)
	resolved.MessageFS = cfg.MessageFS
	if cfg.MissingBehavior != "" {
		behavior, err := normalizeMissingBehavior(cfg.MissingBehavior)
		if err != nil {
			return resolvedConfig{}, err
		}
		resolved.MissingBehavior = behavior
	}

	for _, path := range resolved.MessageFiles {
		if err := validateMessageFile(path); err != nil {
			return resolvedConfig{}, err
		}
	}

	return resolved, nil
}

func buildBundle(cfg resolvedConfig) (*goi18n.Bundle, error) {
	bundle := newBundle(cfg.DefaultLanguage)
	for _, file := range cfg.Catalog.files {
		if err := bundle.AddMessages(file.Tag, file.Messages...); err != nil {
			return nil, fmt.Errorf("load built-in message file %q: %w", file.Path, err)
		}
	}

	for _, path := range cfg.MessageFiles {
		var err error
		if cfg.MessageFS == nil {
			_, err = bundle.LoadMessageFile(path)
		} else {
			_, err = bundle.LoadMessageFileFS(cfg.MessageFS, filepath.ToSlash(path))
		}
		if err != nil {
			return nil, fmt.Errorf("load message file %q: %w", path, err)
		}
	}
	return bundle, nil
}

func newBundle(defaultLanguage language.Tag) *goi18n.Bundle {
	bundle := goi18n.NewBundle(defaultLanguage)
	bundle.RegisterUnmarshalFunc(messageFormatYAML, yaml.Unmarshal)
	bundle.RegisterUnmarshalFunc(messageFormatYML, yaml.Unmarshal)
	return bundle
}

func normalizeMissingBehavior(behavior MissingBehavior) (MissingBehavior, error) {
	switch MissingBehavior(strings.ToLower(string(behavior))) {
	case MissingBehaviorError:
		return MissingBehaviorError, nil
	case MissingBehaviorUseID:
		return MissingBehaviorUseID, nil
	default:
		return "", fmt.Errorf("unsupported missing behavior %q", behavior)
	}
}

func validateMessageFile(path string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("message file path is empty")
	}

	switch strings.ToLower(filepath.Ext(path)) {
	case fileExtensionJSON, fileExtensionYAML, fileExtensionYML:
		return nil
	default:
		return fmt.Errorf("unsupported message file extension %q for %q", filepath.Ext(path), path)
	}
}

func isMissingMessageError(err error) bool {
	var missing *goi18n.MessageNotFoundErr
	return errors.As(err, &missing)
}
