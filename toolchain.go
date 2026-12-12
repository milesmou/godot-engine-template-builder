package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

type bundledToolchain struct {
	python string
	scons  string
	sdk    string
	node   string
	cache  string
}

type toolchainStatus struct {
	InvalidSDK bool   `json:"invalidSDK"`
	Ready      bool   `json:"ready"`
	Python     string `json:"python"`
	SCons      string `json:"scons"`
	Emscripten string `json:"emscripten"`
	Detail     string `json:"detail"`
}

func supportedSDK(version string) bool {
	return version == "4.0.11" || version == "6.0.12"
}

func emscriptenVersion(godotVersion string) string {
	// Match the EM_VERSION in Godot's Web build workflow for each release.
	if strings.HasPrefix(godotVersion, "4.8.") {
		return "6.0.12"
	}
	return "4.0.11"
}

func toolchainPaths(root, cache, version string) bundledToolchain {
	sdk := filepath.Join(root, "emscripten", version)
	python := filepath.Join(root, "python", "bin", "python3")
	node := filepath.Join(sdk, "node", "node")
	if runtime.GOOS == "windows" {
		python = filepath.Join(root, "python", "python.exe")
		node += ".exe"
	}
	return bundledToolchain{
		python: python,
		scons:  filepath.Join(root, "scons", "run.py"),
		sdk:    sdk,
		node:   node,
		cache:  filepath.Join(cache, "emscripten", version),
	}
}

func (tools bundledToolchain) emcc() string {
	return filepath.Join(tools.sdk, "upstream", "emscripten", "emcc.py")
}

func (tools bundledToolchain) emscriptenConfig() (string, error) {
	if err := os.MkdirAll(tools.cache, 0700); err != nil {
		return "", err
	}
	upstream := filepath.Join(tools.sdk, "upstream")
	// Use the selected compiler and Node even when an SDK is already active on the machine.
	config := "LLVM_ROOT = " + strconv.Quote(filepath.ToSlash(filepath.Join(upstream, "bin"))) + "\n" +
		"BINARYEN_ROOT = " + strconv.Quote(filepath.ToSlash(upstream)) + "\n" +
		"NODE_JS = [" + strconv.Quote(filepath.ToSlash(tools.node)) + "]\n"
	file, err := os.CreateTemp(tools.cache, "config-*.py")
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	if _, err := file.WriteString(config); err != nil {
		_ = os.Remove(file.Name())
		return "", err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}

func runVersion(ctx context.Context, python string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, python, args...)
	cmd.Env = cleanToolEnvironment(env...)
	hideToolWindow(cmd)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%w %s", err, strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output)), nil
}

func cleanToolEnvironment(extra ...string) []string {
	var environment []string
	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		name = strings.ToUpper(name)
		if name == "EMSDK" || strings.HasPrefix(name, "EM_") || strings.HasPrefix(name, "EMSDK_") {
			continue
		}
		environment = append(environment, variable)
	}
	return append(environment, extra...)
}

func (*Desktop) CheckToolchain(ctx context.Context, version, path string) toolchainStatus {
	status := toolchainStatus{Emscripten: version}
	root, cache, err := toolchainDirectories()
	if err != nil {
		status.Detail = err.Error()
		return status
	}
	tools, err := resolveTools(root, cache, version, path)
	if err != nil {
		status.Detail = err.Error()
		status.InvalidSDK = true
		return status
	}
	status = checkToolchain(ctx, tools, version)
	if path != "" && !status.Ready && status.SCons != "" {
		status.InvalidSDK = true
	}
	return status
}

func toolchainDirectories() (string, string, error) {
	data, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", "", err
	}
	cache, err := mygo.App.Path(mygo.PathCache)
	return filepath.Join(data, "toolchain", runtime.GOOS+"-"+runtime.GOARCH), cache, err
}

func checkToolchain(ctx context.Context, tools bundledToolchain, version string) toolchainStatus {
	status := toolchainStatus{Emscripten: version}
	for _, file := range []string{tools.python, tools.scons, tools.node, tools.emcc()} {
		if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
			status.Detail = "缺少 " + filepath.Base(file)
			return status
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	var err error
	status.Python, err = runVersion(ctx, tools.python, nil, "-IB", "--version")
	if err == nil {
		status.SCons, err = runVersion(ctx, tools.python, nil, "-IB", tools.scons, "--version")
	}
	if err == nil {
		_, err = runVersion(ctx, tools.node, nil, "--version")
	}
	if err == nil {
		var config string
		config, err = tools.emscriptenConfig()
		if err == nil {
			defer os.Remove(config)
			var output string
			env := []string{"EM_CONFIG=" + config, "EM_CACHE=" + tools.cache}
			output, err = runVersion(ctx, tools.python, env, "-EsB", tools.emcc(), "--version")
			if err == nil && !strings.Contains(output, version) {
				err = fmt.Errorf("Emscripten 版本检查需要 %s", version)
			}
		}
	}
	if err != nil {
		status.Detail = err.Error()
		return status
	}
	status.Ready = true
	return status
}
