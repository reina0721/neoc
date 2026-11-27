// Command identity-gen 从身份清单生成并校验编译期和交付标识。
package main

import (
	"bytes"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
)

const regenerationCommand = "go run ./internal/tools/identity-gen --write"

func main() {
	write := flag.Bool("write", false, "更新身份生成物和项目内 Go module 引用")
	check := flag.Bool("check", false, "只读校验身份生成物")
	flag.Parse()
	if *write == *check || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	updated, err := run(".", *write)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if updated > 0 {
		fmt.Printf("identity-gen: 已更新 %d 个文件\n", updated)
	} else {
		fmt.Println("identity-gen: 身份生成物已同步")
	}
}

func run(directory string, write bool) (_ int, resultErr error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return 0, fmt.Errorf("打开源码根目录: %w", err)
	}
	defer func() {
		resultErr = errors.Join(resultErr, root.Close())
	}()
	identity, err := readIdentity(root)
	if err != nil {
		return 0, err
	}
	updates, err := planUpdates(root, identity, write)
	if err != nil {
		return 0, err
	}
	if !write && len(updates) != 0 {
		paths := make([]string, 0, len(updates))
		for _, update := range updates {
			paths = append(paths, update.path)
		}
		return 0, fmt.Errorf("identity-gen: 身份生成物有差异，请运行 %s\n- %s", regenerationCommand, strings.Join(paths, "\n- "))
	}
	for index, update := range updates {
		if err := update.write(root); err != nil {
			return index, fmt.Errorf("更新 %s: %w", update.path, err)
		}
	}
	return len(updates), nil
}

type fileUpdate struct {
	path    string
	content []byte
	mode    fs.FileMode
}

func planUpdates(root *os.Root, identity projectIdentity, write bool) ([]fileUpdate, error) {
	var updates []fileUpdate
	for _, output := range identity.generatedFiles() {
		update, changed, err := output.plan(root)
		if err != nil {
			return nil, err
		}
		if changed {
			updates = append(updates, update)
		}
	}
	for _, target := range identity.managedFiles() {
		current, mode, err := readRegularFile(root, target.path)
		if err != nil {
			return nil, err
		}
		wanted, err := renderManagedBlocks(current, target.blocks)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", target.path, err)
		}
		if !bytes.Equal(current, wanted) {
			updates = append(updates, fileUpdate{path: target.path, content: wanted, mode: mode})
		}
	}
	const moduleFile = "go.mod"
	current, mode, err := readRegularFile(root, moduleFile)
	if err != nil {
		return nil, err
	}
	oldModule, wanted, err := replaceModuleDirective(current, identity.modulePath())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", moduleFile, err)
	}
	if oldModule != identity.modulePath() {
		if write {
			importUpdates, err := planImports(root, oldModule, identity.modulePath())
			if err != nil {
				return nil, err
			}
			updates = append(updates, importUpdates...)
		}
		// 保持原 module 路径可读，直到所有引用都写入。生成器自身不依赖这些包，
		// 中途中断后可以按同一路径重试，已经换名的 import 会直接跳过。
		updates = append(updates, fileUpdate{path: moduleFile, content: wanted, mode: mode})
	}
	return updates, nil
}

func readRegularFile(root *os.Root, path string) ([]byte, fs.FileMode, error) {
	info, err := root.Lstat(path)
	if err != nil {
		return nil, 0, fmt.Errorf("检查 %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, 0, fmt.Errorf("%s 必须是普通文件", path)
	}
	content, err := root.ReadFile(path)
	if err != nil {
		return nil, 0, fmt.Errorf("读取 %s: %w", path, err)
	}
	return content, info.Mode().Perm(), nil
}

func (update fileUpdate) write(root *os.Root) (resultErr error) {
	// 临时文件放在同一目录，使替换不会跨文件系统，也不会暴露截断的生成物。
	temp := path.Join(path.Dir(update.path), ".identity-"+rand.Text()+".tmp")
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if resultErr != nil {
			resultErr = errors.Join(resultErr, root.Remove(temp))
		}
	}()
	_, writeErr := file.Write(update.content)
	if err := errors.Join(writeErr, file.Chmod(update.mode), file.Close()); err != nil {
		return err
	}
	return root.Rename(temp, update.path)
}
