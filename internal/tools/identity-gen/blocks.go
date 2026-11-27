package main

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	beginBlock = "# identity:begin "
	endBlock   = "# identity:end "
)

type managedBlock struct {
	id      string
	content string
}

type managedFile struct {
	path   string
	blocks []managedBlock
}

func (identity projectIdentity) managedFiles() []managedFile {
	slug := identity.slug()
	yamlSlug := strconv.Quote(slug)
	return []managedFile{
		{path: "Dockerfile", blocks: []managedBlock{
			{id: "docker-identity-args", content: "ARG APP_DISPLAY_NAME=" + identity.DisplayName + "\nARG SOURCE=" + identity.repositoryURL()},
			{id: "docker-runtime-files", content: "COPY --chown=nonroot:nonroot --from=build /out/app /app/" + slug + "\nCOPY --chown=nonroot:nonroot config.example.yaml /app/" + identity.ConfigFilename},
			{id: "docker-entrypoint", content: `ENTRYPOINT ["/app/` + slug + `"]`},
		}},
		{path: ".goreleaser.yaml", blocks: []managedBlock{
			{id: "release-project", content: "project_name: " + yamlSlug},
			{id: "release-binary", content: "    binary: " + yamlSlug},
		}},
		{path: ".github/workflows/container.yml", blocks: []managedBlock{
			{id: "container-image-tag", content: "      IMAGE_TAG: " + slug + ":ci"},
		}},
		{path: ".github/workflows/release.yml", blocks: []managedBlock{
			{id: "release-repository", content: "    if: github.repository == '" + identity.Repository + "'"},
		}},
		{path: ".gitignore", blocks: []managedBlock{
			{id: "local-config-filename", content: identity.localConfigPaths("/")},
		}},
		{path: ".dockerignore", blocks: []managedBlock{
			{id: "docker-config-filename", content: identity.localConfigPaths("")},
		}},
		{path: "config.example.yaml", blocks: []managedBlock{
			{id: "config-title", content: "# " + identity.DisplayName + " 全量配置示例。"},
			{id: "config-runtime-defaults", content: fmt.Sprintf(
				"# 如果手工复制本文件为 %[1]s，仍需先执行 db migrate up 再启动 Service。\n#\n"+
					"# 环境变量使用 %[2]s 前缀，并以双下划线分隔嵌套字段。\n"+
					"# 例如 %[2]sDATABASE__DRIVER、%[2]sDATABASE__DSN、%[2]sLOGGER__LEVEL。",
				identity.ConfigFilename, identity.EnvironmentPrefix)},
			{id: "config-scheduler-namespace", content: "    namespace: " + identity.schedulerNamespace()},
			{id: "config-observability-service", content: "  serviceName: " + yamlSlug},
		}},
	}
}

func (identity projectIdentity) localConfigPaths(prefix string) string {
	paths := []string{prefix + identity.ConfigFilename}
	for _, conventional := range []string{"config.yaml", "config.yml", "config.json"} {
		if conventional != identity.ConfigFilename {
			paths = append(paths, prefix+conventional)
		}
	}
	return strings.Join(paths, "\n")
}

// renderManagedBlocks 仅替换标记之间的生成内容，保留文件中手写的配置和格式。
func renderManagedBlocks(current []byte, blocks []managedBlock) ([]byte, error) {
	byID := make(map[string]string, len(blocks))
	for _, block := range blocks {
		byID[block.id] = block.content
	}
	seen := make(map[string]bool, len(blocks))
	var out strings.Builder
	out.Grow(len(current))
	open := ""
	for line := range strings.SplitAfterSeq(string(current), "\n") {
		marker := strings.TrimSpace(line)
		if id, ok := strings.CutPrefix(marker, beginBlock); ok {
			content, known := byID[id]
			if !known || seen[id] || open != "" || !strings.HasSuffix(line, "\n") {
				return nil, fmt.Errorf("位置无效、未知或重复的身份块 %q", id)
			}
			open = id
			seen[id] = true
			out.WriteString(line)
			ending := "\n"
			if strings.HasSuffix(line, "\r\n") {
				ending = "\r\n"
			}
			out.WriteString(strings.ReplaceAll(content+"\n", "\n", ending))
			continue
		}
		if id, ok := strings.CutPrefix(marker, endBlock); ok {
			if open != id {
				return nil, fmt.Errorf("未匹配的身份块结束标记 %q", id)
			}
			open = ""
			out.WriteString(line)
			continue
		}
		if open == "" {
			out.WriteString(line)
		}
	}
	if open != "" {
		return nil, fmt.Errorf("缺少身份块 %q 的结束标记", open)
	}
	for _, block := range blocks {
		if !seen[block.id] {
			return nil, fmt.Errorf("缺少身份块 %q", block.id)
		}
	}
	return []byte(out.String()), nil
}
