package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const emscriptenAssets = "https://storage.googleapis.com/webassembly/emscripten-releases-builds/"
const sconsAsset = "https://files.pythonhosted.org/packages/ce/bf/931fb9fbb87234c32b8b1b1c15fba23472a10777c12043336675633809a7/scons-4.10.1-py3-none-any.whl"

const sconsLauncher = `from pathlib import Path
import sys
sys.path.insert(0, str(Path(__file__).resolve().parent))
import SCons
from SCons.Script import main
if sys.argv[1:] == ['--version']:
    print(SCons.__version__)
else:
    main()
`

type toolAsset struct {
	url     string
	sha256  string
	mirrors []string
}

type toolAssets struct {
	python, scons, node, compiler toolAsset
	nodeFolder                    string
}

func assetsForSDK(version string) (toolAssets, error) {
	if !supportedSDK(version) {
		return toolAssets{}, fmt.Errorf("不支持的 emsdk 版本 %q", version)
	}
	revision, nodeVersion, compilerHash := "7033fec38817ec01909b044ea0193ddd5057255c", "22.16.0",
		"bd2094ca9bde5df25020a46ece7f56b622d1d22214fbd12950b01b952dd40084"
	if version == "6.0.12" {
		revision, nodeVersion, compilerHash = "6e9f6885cb17a3d6c8fd488a5cff730f50aba61d", "24.19.0",
			"51ac2e51a2c6eeba09fa04418496750662b5c1f022665814b0ee8f557c8328c9"
	}
	const pythonBase = "https://github.com/astral-sh/python-build-standalone/releases/download/"
	var pythonTriple, pythonHash, platformName, archive, nodePlatform string
	switch {
	case runtime.GOOS == "windows" && runtime.GOARCH == "amd64":
		pythonTriple, platformName, archive, nodePlatform = "x86_64-pc-windows-msvc", "win", "wasm-binaries.zip", "win-x64"
		pythonHash = "98bbe6a0d798bcbad142e96e5930a330e4dc407638e898b515c51eb73a27580d"
	case runtime.GOOS == "darwin" && runtime.GOARCH == "amd64":
		pythonTriple, platformName, archive, nodePlatform = "x86_64-apple-darwin", "mac", "wasm-binaries.tar.xz", "darwin-x64"
		pythonHash = "01cedae5d4a66ac570e13cb35fa570d0e79ba8e9affd4518a5d85b6c2b98ff10"
		compilerHash = ""
	case runtime.GOOS == "darwin" && runtime.GOARCH == "arm64":
		pythonTriple, platformName, archive, nodePlatform = "aarch64-apple-darwin", "mac", "wasm-binaries-arm64.tar.xz", "darwin-arm64"
		pythonHash = "30a18bcb9ab75e485b4bf4e5d783dde165571e7e42c56dff47a2d2c5345183a4"
		compilerHash = ""
	default:
		return toolAssets{}, fmt.Errorf("当前系统或架构不支持安装编译工具")
	}
	nodeFolder := "node-v" + nodeVersion + "-" + nodePlatform
	nodeSuffix := ".tar.gz"
	if runtime.GOOS == "windows" {
		nodeSuffix = ".zip"
	}
	nodePath := "v" + nodeVersion + "/" + nodeFolder + nodeSuffix
	nodeHashes := map[string][2]string{
		"win-x64":      {"21c2d9735c80b8f86dab19305aa6a9f6f59bbc808f68de3eef09d5832e3bfbbd", "57f71ab3652e797d84acddc79c81cc9ff1c6ddb2a1974cdb83f00fee9bff4c73"},
		"darwin-x64":   {"838d400f7e66c804e5d11e2ecb61d6e9e878611146baff69d6a2def3cc23f4ac", "d1b5e999db158c62fe8f7267a4476b035d8bd93b1a605bac24a3f0dd166e3316"},
		"darwin-arm64": {"1d7f34ec4c03e12d8b33481e5c4560432d7dc31a0ef3ff5a4d9a8ada7cf6ecc9", "8294b7aa9b03997481c06babf1e8b270c859358f27da57a11509afe537ac381d"},
	}
	nodeIndex := 0
	if version == "6.0.12" {
		nodeIndex = 1
	}
	pythonPath := "20261026/cpython-3.14.10%2B20261026-" + pythonTriple + "-install_only.tar.gz"
	compilerPath := platformName + "/" + revision + "/" + archive
	var compilerMirrors []string
	if mirror, err := url.Parse(os.Getenv("EMSDK_MIRROR_URL")); err == nil &&
		mirror.Scheme == "https" && mirror.Host != "" && mirror.User == nil && mirror.RawQuery == "" && mirror.Fragment == "" {
		compilerMirrors = append(compilerMirrors, strings.TrimRight(mirror.String(), "/")+"/"+compilerPath)
	}
	return toolAssets{
		python: toolAsset{pythonBase + pythonPath, pythonHash, []string{
			"https://mirror.nju.edu.cn/github-release/astral-sh/python-build-standalone/" + pythonPath,
			"https://registry.npmmirror.com/-/binary/python-build-standalone/" + pythonPath,
		}},
		scons: toolAsset{sconsAsset, "bd9d1c52f908d874eba92a8c0c0a8dcf2ed9f3b88ab956d0fce1da479c4e7126", []string{
			strings.Replace(sconsAsset, "https://files.pythonhosted.org/", "https://mirrors.tuna.tsinghua.edu.cn/pypi/web/", 1),
			strings.Replace(sconsAsset, "https://files.pythonhosted.org/", "https://mirrors.huaweicloud.com/repository/pypi/", 1),
		}},
		node: toolAsset{"https://nodejs.org/dist/" + nodePath, nodeHashes[nodePlatform][nodeIndex], []string{
			"https://registry.npmmirror.com/-/binary/node/" + nodePath,
			"https://mirrors.huaweicloud.com/nodejs/" + nodePath,
		}},
		compiler:   toolAsset{emscriptenAssets + compilerPath, compilerHash, compilerMirrors},
		nodeFolder: nodeFolder,
	}, nil
}

var installToolchainLock sync.Mutex

func (desktop *Desktop) InstallToolchain(ctx context.Context, version, path string) error {
	if !installToolchainLock.TryLock() {
		return fmt.Errorf("已有编译工具安装任务在运行")
	}
	defer installToolchainLock.Unlock()
	toolInstallProgress.set("preparing", "", 0, 0)
	defer toolInstallProgress.set("", "", 0, 0)
	root, cache, err := toolchainDirectories()
	if err != nil {
		return err
	}
	current, err := resolveTools(root, cache, version, path)
	if err != nil {
		return err
	}
	if checkToolchain(ctx, current, version).Ready {
		return nil
	}
	assets, err := assetsForSDK(version)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Minute)
	defer cancel()
	return installTools(ctx, root, cache, version, assets, current, path != "")
}

func installTools(ctx context.Context, root, cache, version string, assets toolAssets, current bundledToolchain, local bool) error {
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(root, ".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	staged := toolchainPaths(stage, cache, version)
	downloads := filepath.Join(cache, "toolchain-downloads")

	if _, err := runVersion(ctx, current.python, nil, "-IB", "-c", "import compression.zstd"); err != nil {
		if err := unpackTool(ctx, downloads, "Python", assets.python, stage); err != nil {
			return fmt.Errorf("安装 Python：%w", err)
		}
		toolInstallProgress.set("checking", "Python", 0, 0)
		if _, err := runVersion(ctx, staged.python, nil, "-IB", "-c", "import compression.zstd"); err != nil {
			return fmt.Errorf("检查 Python：%w", err)
		}
		if err := publishTool(filepath.Join(stage, "python"), filepath.Join(root, "python")); err != nil {
			return err
		}
	}
	if output, err := runVersion(ctx, current.python, nil, "-IB", current.scons, "--version"); err != nil || output != "4.10.1" {
		if err := os.MkdirAll(filepath.Dir(staged.scons), 0700); err != nil {
			return err
		}
		if err := unpackTool(ctx, downloads, "SCons", assets.scons, filepath.Dir(staged.scons)); err != nil {
			return fmt.Errorf("安装 SCons：%w", err)
		}
		if err := os.WriteFile(staged.scons, []byte(sconsLauncher), 0600); err != nil {
			return err
		}
		if err := publishTool(filepath.Dir(staged.scons), filepath.Dir(current.scons)); err != nil {
			return err
		}
	}
	toolInstallProgress.set("checking", "编译工具", 0, 0)
	if status := checkToolchain(ctx, current, version); status.Ready {
		return nil
	} else if local {
		return fmt.Errorf("检查本地 emsdk 失败：%s", status.Detail)
	}
	if err := os.MkdirAll(staged.sdk, 0700); err != nil {
		return err
	}
	if err := unpackTool(ctx, downloads, "Node.js", assets.node, staged.sdk); err != nil {
		return fmt.Errorf("安装 Node.js：%w", err)
	}
	if err := os.Rename(filepath.Join(staged.sdk, assets.nodeFolder), filepath.Join(staged.sdk, "node")); err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		if err := os.Rename(filepath.Join(staged.sdk, "node", "bin", "node"), staged.node); err != nil {
			return err
		}
	}
	compilerName := "Emscripten " + version
	if err := unpackTool(ctx, downloads, compilerName, assets.compiler, staged.sdk, "--exclude", "install/emscripten/test"); err != nil {
		return fmt.Errorf("安装 Emscripten %s：%w", version, err)
	}
	if err := os.Rename(filepath.Join(staged.sdk, "install"), filepath.Join(staged.sdk, "upstream")); err != nil {
		return err
	}
	staged.python, staged.scons = current.python, current.scons
	toolInstallProgress.set("checking", "编译工具", 0, 0)
	if status := checkToolchain(ctx, staged, version); !status.Ready {
		return fmt.Errorf("校验编译工具失败：%s", status.Detail)
	}
	return publishTool(staged.sdk, current.sdk)
}

func publishTool(source, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	backup := source + ".backup"
	if err := os.Rename(target, backup); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(source, target); err != nil {
		if restore := os.Rename(backup, target); restore != nil && !os.IsNotExist(restore) {
			return fmt.Errorf("%w；恢复旧工具失败：%v", err, restore)
		}
		return err
	}
	return nil
}

func unpackTool(ctx context.Context, downloads, name string, asset toolAsset, dest string, options ...string) error {
	filename, err := toolArchive(ctx, downloads, name, asset)
	if err != nil {
		return err
	}
	if asset.sha256 == "" {
		defer os.Remove(filename)
	}
	toolInstallProgress.set("extracting", name, 0, 0)
	return extractArchive(ctx, filename, dest, options...)
}

func toolArchive(ctx context.Context, downloads, name string, asset toolAsset) (string, error) {
	if err := os.MkdirAll(downloads, 0700); err != nil {
		return "", err
	}
	var archive *os.File
	var err error
	// Only reuse bytes across installations when the asset has a pinned digest.
	if asset.sha256 == "" {
		archive, err = os.CreateTemp(downloads, ".download-*")
	} else {
		archive, err = os.OpenFile(filepath.Join(downloads, asset.sha256), os.O_CREATE|os.O_RDWR, 0600)
	}
	if err != nil {
		return "", err
	}
	err = downloadTool(ctx, name, asset, archive)
	closeErr := archive.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		if asset.sha256 == "" {
			os.Remove(archive.Name())
		}
		return "", err
	}
	return archive.Name(), nil
}

func extractArchive(ctx context.Context, filename, dest string, options ...string) error {
	tar := "/usr/bin/tar"
	if runtime.GOOS == "windows" {
		tar = filepath.Join(os.Getenv("SystemRoot"), "System32", "tar.exe")
	}
	_, err := runVersion(ctx, tar, nil, append([]string{"-xf", filename, "-C", dest}, options...)...)
	return err
}

func downloadTool(ctx context.Context, name string, asset toolAsset, file *os.File) error {
	if asset.sha256 != "" {
		toolInstallProgress.set("verifying", name, 0, 0)
		if verifyArchive(file, asset.sha256) == nil {
			return nil
		}
	}
	client := &http.Client{Timeout: 12 * time.Minute}
	var err error
	sources := downloadCandidates(asset.url, asset.mirrors)
	for index, source := range sources {
		if index > 0 || asset.sha256 == "" {
			if err := file.Truncate(0); err != nil {
				return err
			}
		}
		parsed, parseErr := url.Parse(source)
		if parseErr != nil {
			err = parseErr
			continue
		}
		toolInstallProgress.set("connecting", name, 0, 0)
		sourceContext, cancel := context.WithCancelCause(ctx)
		var switchSource context.CancelCauseFunc
		if index+1 < len(sources) {
			switchSource = cancel
		}
		toolInstallProgress.beginSource(parsed.Host, switchSource)
		for attempt := 0; attempt < 2; attempt++ {
			err = downloadToolAttempt(sourceContext, client, name, source, file)
			if sourceContext.Err() != nil {
				break
			}
			if err != nil {
				continue
			}
			toolInstallProgress.set("verifying", name, 0, 0)
			err = verifyArchive(file, asset.sha256)
			if err == nil {
				break
			}
			// A corrupt cached prefix must not survive the retry.
			if truncateErr := file.Truncate(0); truncateErr != nil {
				err = truncateErr
				break
			}
		}
		switched := toolInstallProgress.finishSource(sourceContext)
		cancel(nil)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if switched {
			continue
		}
		if err == nil {
			return nil
		}
	}
	return err
}

func verifyArchive(file *os.File, expected string) error {
	if expected == "" {
		return nil
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return err
	}
	if hex.EncodeToString(digest.Sum(nil)) != expected {
		return fmt.Errorf("下载校验失败")
	}
	return nil
}

func downloadToolAttempt(ctx context.Context, client *http.Client, name, url string, file *os.File) error {
	offset, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	if offset > 0 {
		request.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	toolInstallProgress.set("connecting", name, offset, 0)
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	total := max(response.ContentLength, 0)
	switch {
	case response.StatusCode == http.StatusRequestedRangeNotSatisfiable && offset > 0:
		if err := file.Truncate(0); err != nil {
			return err
		}
		return fmt.Errorf("下载位置已失效")
	case response.StatusCode == http.StatusOK:
		if err := file.Truncate(0); err != nil {
			return err
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return err
		}
		offset = 0
	case response.StatusCode == http.StatusPartialContent && offset > 0:
		rangeHeader := response.Header.Get("Content-Range")
		if !strings.HasPrefix(rangeHeader, fmt.Sprintf("bytes %d-", offset)) {
			return fmt.Errorf("服务器返回的下载位置不正确")
		}
		total = 0
		if _, size, ok := strings.Cut(rangeHeader, "/"); ok {
			if value, err := strconv.ParseInt(size, 10, 64); err == nil && value >= offset {
				total = value
			}
		}
	default:
		return fmt.Errorf("下载失败（HTTP %d）", response.StatusCode)
	}
	toolInstallProgress.set("downloading", name, offset, total)
	count, err := io.Copy(downloadProgressWriter{destination: file, tracker: &toolInstallProgress}, response.Body)
	if err == nil && total > 0 && offset+count != total {
		return io.ErrUnexpectedEOF
	}
	return err
}
