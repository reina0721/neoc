package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

const manifestPath = ".scaffold/identity.yaml"

type projectIdentity struct {
	SchemaVersion     int    `yaml:"schema_version"`
	DisplayName       string `yaml:"display_name"`
	Repository        string `yaml:"repository"`
	EnvironmentPrefix string `yaml:"environment_prefix"`
	ConfigFilename    string `yaml:"config_filename"`
}

func readIdentity(root *os.Root) (projectIdentity, error) {
	content, _, err := readRegularFile(root, manifestPath)
	if err != nil {
		return projectIdentity{}, err
	}
	identity, err := parseIdentity(content)
	if err != nil {
		return projectIdentity{}, fmt.Errorf("%s: %w", manifestPath, err)
	}
	return identity, nil
}

var (
	displayNamePattern       = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*(?:-[A-Za-z0-9]+)*$`)
	repositoryPattern        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)
	environmentPrefixPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]*_$`)
	configFilenamePattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.(yaml|yml)$`)
	windowsDeviceStemPattern = regexp.MustCompile(`(?i)^(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])$`)
)

func parseIdentity(content []byte) (projectIdentity, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	decoder.KnownFields(true)
	var identity projectIdentity
	if err := decoder.Decode(&identity); err != nil {
		return projectIdentity{}, err
	}
	var additional yaml.Node
	if err := decoder.Decode(&additional); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("身份清单只能包含一个 YAML 文档")
		}
		return projectIdentity{}, err
	}
	if identity.SchemaVersion != 1 {
		return projectIdentity{}, fmt.Errorf("不支持的 schema_version %d", identity.SchemaVersion)
	}
	if !displayNamePattern.MatchString(identity.DisplayName) {
		return projectIdentity{}, errors.New("display_name 须以英文字母开头，字母和数字可用连字符分隔")
	}
	owner, repository, _ := strings.Cut(identity.Repository, "/")
	if !repositoryPattern.MatchString(identity.Repository) || strings.HasSuffix(repository, ".") ||
		hasWindowsDeviceStem(owner) || hasWindowsDeviceStem(repository) {
		return projectIdentity{}, errors.New("repository 须使用兼容 Go module 和 Windows 路径的 GitHub owner/name 格式")
	}
	if !environmentPrefixPattern.MatchString(identity.EnvironmentPrefix) {
		return projectIdentity{}, errors.New("environment_prefix 须使用大写字母、数字或下划线，并以字母开头、下划线结尾")
	}
	if !configFilenamePattern.MatchString(identity.ConfigFilename) || hasWindowsDeviceStem(identity.ConfigFilename) ||
		strings.EqualFold(identity.ConfigFilename, "config.example.yaml") {
		return projectIdentity{}, errors.New("config_filename 须为不含目录且与示例文件不同的 YAML 文件名")
	}
	return identity, nil
}

func hasWindowsDeviceStem(value string) bool {
	stem, _, _ := strings.Cut(value, ".")
	return windowsDeviceStemPattern.MatchString(stem)
}

func (identity projectIdentity) slug() string {
	return strings.ToLower(identity.DisplayName)
}

func (identity projectIdentity) modulePath() string {
	return "github.com/" + identity.Repository
}

func (identity projectIdentity) repositoryURL() string {
	return "https://" + identity.modulePath()
}

func (identity projectIdentity) sessionCookieName() string {
	return "__Host-" + identity.slug() + "_iam_session"
}

func (identity projectIdentity) schedulerNamespace() string {
	return identity.slug() + ":scheduler"
}
