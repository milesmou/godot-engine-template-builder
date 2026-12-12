package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
)

type localSDK struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	node    string
}

var sdkRelease = regexp.MustCompile(`^([0-9]+\.[0-9]+\.[0-9]+)(-git)?$`)

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func inspectSDK(path string) (localSDK, error) {
	if !filepath.IsAbs(path) {
		return localSDK{}, fmt.Errorf("请选择 emsdk 根目录")
	}
	path = filepath.Clean(path)
	upstream := filepath.Join(path, "upstream")
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	for _, file := range []string{"emscripten/emcc.py", "bin/clang" + suffix, "bin/wasm-opt" + suffix} {
		if !regularFile(filepath.Join(upstream, file)) {
			return localSDK{}, fmt.Errorf("缺少 upstream/%s，请选择已安装完整工具链的 emsdk 根目录", file)
		}
	}
	raw, err := os.ReadFile(filepath.Join(upstream, "emscripten", "emscripten-version.txt"))
	if err != nil {
		return localSDK{}, fmt.Errorf("读取 Emscripten 版本失败：%w", err)
	}
	match := sdkRelease.FindStringSubmatch(strings.Trim(strings.TrimSpace(string(raw)), `"'`))
	if match == nil {
		return localSDK{}, fmt.Errorf("无法识别 Emscripten 版本")
	}
	sdk := localSDK{Path: path, Version: match[1]}
	nodeRoot := filepath.Join(path, "node")
	entries, _ := os.ReadDir(nodeRoot)
	dirs := []string{nodeRoot}
	for _, entry := range entries {
		if entry.IsDir() {
			dirs = append(dirs, filepath.Join(nodeRoot, entry.Name()))
		}
	}
	for _, dir := range dirs {
		for _, sub := range []string{"", "bin"} {
			node := filepath.Join(dir, sub, "node"+suffix)
			if regularFile(node) {
				sdk.node = node
				return sdk, nil
			}
		}
	}
	sdk.node, err = exec.LookPath("node" + suffix)
	if err != nil {
		return localSDK{}, fmt.Errorf("emsdk 和系统 PATH 中都找不到 Node.js")
	}
	return sdk, nil
}

func (*Desktop) ChooseSDK(ctx context.Context) (localSDK, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: mygo.CallerWindow(ctx), Title: "选择本地 emsdk 根目录（包含 upstream）", Directory: true})
	if err != nil || len(paths) == 0 {
		return localSDK{}, err
	}
	return inspectSDK(paths[0])
}

func resolveTools(root, cache, version, path string) (bundledToolchain, error) {
	if path == "" {
		if !supportedSDK(version) {
			return bundledToolchain{}, fmt.Errorf("不支持的 emsdk 版本 %q", version)
		}
		return toolchainPaths(root, cache, version), nil
	}
	sdk, err := inspectSDK(path)
	if err != nil {
		return bundledToolchain{}, err
	}
	if version != sdk.Version {
		return bundledToolchain{}, fmt.Errorf("本地 emsdk 已变为 %s，请重新选择目录", sdk.Version)
	}
	tools := toolchainPaths(root, cache, sdk.Version)
	tools.sdk, tools.node = sdk.Path, sdk.node
	return tools, nil
}
