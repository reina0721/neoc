package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
)

var moduleDirective = regexp.MustCompile(`(?m)^[\t ]*module[\t ]+("[^"\r\n]+"|[^\t \r\n"]+)`)

func replaceModuleDirective(content []byte, module string) (string, []byte, error) {
	matches := moduleDirective.FindAllSubmatchIndex(content, 2)
	if len(matches) != 1 {
		return "", nil, errors.New("需要唯一的 module 声明")
	}
	start, end := matches[0][2], matches[0][3]
	current := string(content[start:end])
	replacement := module
	if current[0] == '"' {
		unquoted, err := strconv.Unquote(current)
		if err != nil {
			return "", nil, fmt.Errorf("解析带引号的 module 声明: %w", err)
		}
		current = unquoted
		replacement = strconv.Quote(module)
	}
	if current == module {
		return current, content, nil
	}
	var output bytes.Buffer
	output.Write(content[:start])
	output.WriteString(replacement)
	output.Write(content[end:])
	return current, output.Bytes(), nil
}

func planImports(root *os.Root, from, to string) ([]fileUpdate, error) {
	var updates []fileUpdate
	for _, source := range []string{"cmd", "components", "internal", "pkg"} {
		err := fs.WalkDir(root.FS(), source, func(name string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() && name != source {
				if strings.HasPrefix(entry.Name(), ".") {
					return fs.SkipDir
				}
				_, err := root.Lstat(path.Join(name, "go.mod"))
				if err == nil {
					return fs.SkipDir
				}
				if !errors.Is(err, fs.ErrNotExist) {
					return err
				}
			}
			if !entry.Type().IsRegular() || path.Ext(name) != ".go" {
				return nil
			}
			current, mode, err := readRegularFile(root, name)
			if err != nil {
				return err
			}
			wanted, err := replaceImports(name, current, from, to)
			if err != nil {
				return err
			}
			if !bytes.Equal(current, wanted) {
				updates = append(updates, fileUpdate{path: name, content: wanted, mode: mode})
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("检查 %s 下的 Go imports: %w", source, err)
		}
	}
	return updates, nil
}

func replaceImports(path string, content []byte, from, to string) ([]byte, error) {
	files := token.NewFileSet()
	source, err := parser.ParseFile(files, path, content, parser.ImportsOnly)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	previous := 0
	for _, decl := range source.Decls {
		imports := decl.(*ast.GenDecl)
		replacement, start, end, err := replaceImportDeclaration(files, imports, content, from, to)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if replacement == nil {
			continue
		}
		out.Write(content[previous:start])
		out.Write(replacement)
		previous = end
	}
	if previous == 0 {
		return content, nil
	}
	out.Write(content[previous:])
	return out.Bytes(), nil
}

func replaceImportDeclaration(files *token.FileSet, imports *ast.GenDecl, content []byte, from, to string) ([]byte, int, int, error) {
	start := files.Position(imports.Pos()).Offset
	end := files.Position(imports.End()).Offset
	previous := start
	var out bytes.Buffer
	for _, spec := range imports.Specs {
		imp := spec.(*ast.ImportSpec)
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return nil, 0, 0, fmt.Errorf("解析 Go import %s: %w", files.Position(imp.Path.Pos()), err)
		}
		if importPath != from && !strings.HasPrefix(importPath, from+"/") {
			continue
		}
		literalStart := files.Position(imp.Path.Pos()).Offset
		out.Write(content[previous:literalStart])
		out.WriteString(strconv.Quote(to + strings.TrimPrefix(importPath, from)))
		previous = files.Position(imp.Path.End()).Offset
		// 解析器从原始字符串的值中去除了 CR，原始结束偏移要以闭引号为准。
		if content[literalStart] == '`' {
			previous = literalStart + 2 + bytes.IndexByte(content[literalStart+1:], '`')
		}
	}
	if previous == start {
		return nil, 0, 0, nil
	}
	end = max(previous, end)
	out.Write(content[previous:end])

	// go/format 只对完整的 Go 文件排序 import。给当前声明临时加一个包头，
	// 保留整份源文件中声明之外的格式和注释。
	const packageHeader = "package identity\n\n"
	formatted, err := format.Source(append([]byte(packageHeader), out.Bytes()...))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("格式化 Go import 声明: %w", err)
	}
	formatted = bytes.TrimSuffix(bytes.TrimPrefix(formatted, []byte(packageHeader)), []byte("\n"))
	if bytes.Contains(content[start:end], []byte("\r\n")) {
		formatted = bytes.ReplaceAll(formatted, []byte("\n"), []byte("\r\n"))
	}
	return formatted, start, end, nil
}
