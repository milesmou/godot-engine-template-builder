package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

//go:embed web/minigame.json
var minigameConfig []byte

//go:embed scripts/package_minigame.cjs
var minigamePackScript []byte

type minigameSource struct {
	Commit        string   `json:"commit"`
	EditorCommits []string `json:"editorCommits,omitempty"`
}

type minigameBuildProfile struct {
	Disabled []string                  `json:"disabled"`
	Versions map[string]minigameSource `json:"versions"`
}

var minigameProfile = func() minigameBuildProfile {
	var data struct {
		Profile minigameBuildProfile `json:"minigame"`
	}
	if err := json.Unmarshal(minigameConfig, &data); err != nil {
		panic(err)
	}
	return data.Profile
}()

func minigameBuildOptions() []string {
	options := []string{"arch=wasm32", "optimize=size", "wasm_simd=no", "threads=no", "dlink_enabled=no", "javascript_eval=yes", "minizip=yes"}
	for _, module := range minigameProfile.Disabled {
		options = append(options, "module_"+module+"_enabled=no")
	}
	return options
}

func patchMinigameSource(source string) error {
	path := filepath.Join(source, "platform", "web", "detect.py")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	content := string(data)
	switch {
	case strings.Contains(content, "SUPPORT_LONGJMP='wasm'"):
		content = strings.ReplaceAll(content, "SUPPORT_LONGJMP='wasm'", "SUPPORT_LONGJMP='emscripten'")
		return os.WriteFile(path, []byte(content), 0644)
	case strings.Contains(content, "SUPPORT_LONGJMP='emscripten'"):
		return nil
	default:
		return fmt.Errorf("无法识别当前 Godot 源码的 Web longjmp 配置")
	}
}

func packageMinigame(ctx context.Context, tools bundledToolchain, source string, plan buildRequest, log io.Writer) (string, error) {
	archives, err := filepath.Glob(filepath.Join(source, "bin", "godot.web.template_release.wasm32*.zip"))
	if err != nil || len(archives) != 1 {
		return "", fmt.Errorf("找不到唯一的 Minigame Web 编译产物")
	}
	stage, err := os.MkdirTemp(source, ".minigame-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	for _, name := range []string{"godot.js", "godot.wasm"} {
		if err := extractTemplateMember(archives[0], name, filepath.Join(stage, name)); err != nil {
			return "", err
		}
	}
	wasmOpt := "wasm-opt"
	if runtime.GOOS == "windows" {
		wasmOpt += ".exe"
	}
	wasmOpt = filepath.Join(tools.sdk, "upstream", "bin", wasmOpt)
	wasm := filepath.Join(stage, "godot.wasm")
	result, err := runVersion(ctx, wasmOpt, nil, wasm, "--all-features", "--disable-simd", "--disable-relaxed-simd",
		"--disable-threads", "--disable-exception-handling")
	fmt.Fprintln(log, result)
	if err != nil {
		return "", fmt.Errorf("Minigame Wasm 特性验证失败：%w", err)
	}
	script := filepath.Join(stage, "package.cjs")
	if err := os.WriteFile(script, minigamePackScript, 0600); err != nil {
		return "", err
	}
	if _, err := runVersion(ctx, tools.node, nil, "--check", filepath.Join(stage, "godot.js")); err != nil {
		return "", fmt.Errorf("Minigame JavaScript 验证失败：%w", err)
	}
	if _, err := runVersion(ctx, tools.node, nil, script, stage); err != nil {
		return "", fmt.Errorf("Minigame 桥接验证或 Brotli 压缩失败：%w", err)
	}
	spec := minigameProfile.Versions[plan.Version]
	sdkVersion := emscriptenVersion(plan.Version)
	manifestVersion := minigameManifestVersion(plan.Version)
	type artifact struct {
		SHA256 string `json:"sha256"`
	}
	artifacts := make(map[string]artifact)
	for _, name := range []string{"godot.js", "godot.wasm.br"} {
		file, err := os.Open(filepath.Join(stage, name))
		if err != nil {
			return "", err
		}
		hash := sha256.New()
		_, err = io.Copy(hash, file)
		file.Close()
		if err != nil {
			return "", err
		}
		artifacts[name] = artifact{SHA256: fmt.Sprintf("%x", hash.Sum(nil))}
	}
	const revision = 3 // Keep locally built bundles distinct from the plugin's released r1/r2 templates.
	manifest, err := json.MarshalIndent(map[string]any{
		"schema": 1, "godot": struct {
			Version string `json:"version"`
			minigameSource
		}{manifestVersion, spec},
		"emscriptenVersion": sdkVersion, "profile": "2d_full", "target": "release",
		"revision": revision, "bridgeAbi": 1,
		"features":  map[string]bool{"simd": false, "threads": false, "wasmExceptions": false},
		"artifacts": artifacts,
	}, "", "  ")
	if err != nil {
		return "", err
	}
	for name, data := range map[string][]byte{"template.json": manifest, "version.txt": []byte(manifestVersion + "\n")} {
		if err := os.WriteFile(filepath.Join(stage, name), data, 0600); err != nil {
			return "", err
		}
	}
	file, err := os.Create(filepath.Join(stage, "minigame.zip"))
	if err != nil {
		return "", err
	}
	archive := zip.NewWriter(file)
	for _, name := range []string{"godot.js", "godot.wasm.br", "version.txt", "template.json", "GODOT_COPYRIGHT.txt"} {
		path := filepath.Join(stage, name)
		if name == "GODOT_COPYRIGHT.txt" {
			path = filepath.Join(source, "COPYRIGHT.txt")
		}
		if err := addTemplateMember(archive, name, path); err != nil {
			file.Close()
			return "", err
		}
	}
	err = archive.Close()
	closeErr := file.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	tag := strings.TrimSuffix(plan.Version, ".stable") + "-stable"
	filename := fmt.Sprintf("godot_minigame_template_%s_emsdk-%s_2d-full_release_abi-1_r%d.zip", tag, sdkVersion, revision)
	return publishTemplate(file.Name(), plan.Output, "Godot-"+plan.Version+"-minigame-", filename)
}

func minigameManifestVersion(version string) string {
	// The plugin requires the patch component even when Godot's tag omits zero.
	if strings.Count(version, ".") == 2 {
		return strings.TrimSuffix(version, ".stable") + ".0.stable"
	}
	return version
}

func extractTemplateMember(path, name, destination string) error {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer archive.Close()
	input, err := archive.Open(name)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.Create(destination)
	if err != nil {
		return err
	}
	size, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	if size == 0 {
		return fmt.Errorf("Web 模板中的 %s 为空", name)
	}
	return closeErr
}

func addTemplateMember(archive *zip.Writer, name, path string) error {
	input, err := os.Open(path)
	if err != nil {
		return err
	}
	defer input.Close()
	entry, err := archive.Create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(entry, input)
	return err
}
