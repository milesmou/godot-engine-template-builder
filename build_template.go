package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

func checkedOutputDir(path string) (string, error) {
	path = filepath.Clean(strings.TrimSpace(path))
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("请选择输出目录")
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return "", fmt.Errorf("输出目录不存在")
	}
	return path, nil
}

type buildRequest struct {
	SDKPath string   `json:"emsdkPath"`
	SDK     string   `json:"-"`
	Version string   `json:"version"`
	Target  string   `json:"target"`
	Format  string   `json:"format"`
	Output  string   `json:"output"`
	Options []string `json:"options"`
}

type buildStatus struct {
	Running bool   `json:"running"`
	Stage   string `json:"stage"`
	Error   string `json:"error"`
	Output  string `json:"output"`
	LogPath string `json:"logPath"`
	Log     string `json:"log"`
}

type templateBuild struct {
	mu     sync.Mutex
	status buildStatus
}

var activeBuild templateBuild

var supportedGodotVersion = regexp.MustCompile(`^4\.(5(\.[12])?|6(\.[123])?|7(\.[12])?|8)\.stable$`)
var moduleBuildOption = regexp.MustCompile(`^module_[a-z0-9_]+_enabled=no$`)

func (plan *buildRequest) validate() error {
	if plan.Format == "" {
		plan.Format = "web"
	}
	switch plan.Format {
	case "web":
	case "minigame":
		if _, ok := minigameProfile.Versions[plan.Version]; !ok {
			return fmt.Errorf("当前 Godot 版本没有 Minigame 模板配置")
		}
		if plan.Target != "template_release" {
			return fmt.Errorf("Minigame 仅支持 Release 构建")
		}
	default:
		return fmt.Errorf("不支持的模板目标")
	}
	if !supportedGodotVersion.MatchString(plan.Version) {
		return fmt.Errorf("不支持的 Godot 版本")
	}
	plan.SDK = emscriptenVersion(plan.Version)
	if plan.SDKPath != "" {
		if _, err := resolveTools("", "", plan.SDK, plan.SDKPath); err != nil {
			return err
		}
	}
	if plan.Target != "template_release" && plan.Target != "template_debug" {
		return fmt.Errorf("不支持的构建类型")
	}
	output, err := checkedOutputDir(plan.Output)
	if err != nil {
		return err
	}
	plan.Output = output
	if len(plan.Options) > 100 {
		return fmt.Errorf("裁剪选项过多")
	}
	for _, option := range plan.Options {
		if moduleBuildOption.MatchString(option) {
			continue
		}
		switch option {
		case "minizip=no":
			if plan.Format == "minigame" {
				return fmt.Errorf("Minigame 必须启用 Minizip 才能读取游戏资源 ZIP")
			}
		case "disable_2d=yes", "disable_3d=yes", "disable_advanced_gui=yes", "disable_physics_2d=yes",
			"disable_physics_3d=yes", "disable_navigation_2d=yes", "disable_navigation_3d=yes", "disable_xr=yes",
			"disable_overrides=yes", "deprecated=no", "brotli=no", "module_text_server_fb_enabled=yes":
		default:
			return fmt.Errorf("无效裁剪参数 %q", option)
		}
	}
	slices.Sort(plan.Options)
	plan.Options = slices.Compact(plan.Options)
	return nil
}

func (*Desktop) StartBuild(plan buildRequest) error {
	if err := plan.validate(); err != nil {
		return err
	}
	activeBuild.mu.Lock()
	defer activeBuild.mu.Unlock()
	if activeBuild.status.Running {
		return fmt.Errorf("已有构建任务正在运行")
	}
	root, cache, err := toolchainDirectories()
	if err != nil {
		return err
	}
	logs, err := mygo.App.Path(mygo.PathLogs)
	if err != nil {
		return err
	}
	logFile, err := os.CreateTemp(logs, plan.Format+"-*.log")
	if err != nil {
		return err
	}
	if !installToolchainLock.TryLock() {
		logFile.Close()
		os.Remove(logFile.Name())
		return fmt.Errorf("请等待编译工具安装完成")
	}
	activeBuild.status = buildStatus{Running: true, Stage: "正在检查编译工具", LogPath: logFile.Name()}
	go activeBuild.run(plan, root, cache, logFile)
	return nil
}

func (*Desktop) BuildStatus(withLog bool) buildStatus {
	activeBuild.mu.Lock()
	status := activeBuild.status
	activeBuild.mu.Unlock()
	if withLog && status.LogPath != "" {
		status.Log = buildLogTail(status.LogPath)
	}
	return status
}

func buildLogTail(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return ""
	}
	start := max(0, info.Size()-64*1024)
	if _, err := file.Seek(start, io.SeekStart); err != nil {
		return ""
	}
	body, _ := io.ReadAll(io.LimitReader(file, 64*1024))
	if start > 0 {
		_, tail, found := strings.Cut(string(body), "\n")
		if found {
			return "…\n" + tail
		}
	}
	return string(body)
}

func (build *templateBuild) run(plan buildRequest, root, cache string, logFile *os.File) {
	defer installToolchainLock.Unlock()
	defer logFile.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
	defer cancel()
	output, err := build.execute(ctx, plan, root, cache, logFile)
	build.mu.Lock()
	defer build.mu.Unlock()
	build.status.Running = false
	if err != nil {
		fmt.Fprintln(logFile, err)
		build.status.Stage = "构建失败"
		build.status.Error = err.Error()
		return
	}
	fmt.Fprintln(logFile, "模板已写入", output)
	build.status.Stage = "构建完成"
	build.status.Output = output
}

func (build *templateBuild) stage(log io.Writer, stage string) {
	build.mu.Lock()
	build.status.Stage = stage
	build.mu.Unlock()
	fmt.Fprintln(log, stage)
}

func (build *templateBuild) execute(ctx context.Context, plan buildRequest, root, cache string, log io.Writer) (string, error) {
	version := plan.SDK
	fmt.Fprintln(log, "Godot", plan.Version, "· emsdk", version)
	tools, err := resolveTools(root, cache, version, plan.SDKPath)
	if err != nil {
		return "", err
	}
	fmt.Fprintln(log, "emsdk:", tools.sdk)
	if status := checkToolchain(ctx, tools, version); !status.Ready {
		return "", fmt.Errorf("请先安装当前版本的编译工具：%s", status.Detail)
	}
	source, err := build.prepareSource(ctx, cache, plan, log)
	if err != nil {
		return "", err
	}
	label := "Web"
	if plan.Format == "minigame" {
		label = "Minigame"
		if err := patchMinigameSource(source); err != nil {
			return "", err
		}
	}
	build.stage(log, "正在编译 "+label+" 模板")
	args := append([]string{"platform=web", "target=" + plan.Target}, plan.Options...)
	if plan.Format == "minigame" {
		args = append(args, minigameBuildOptions()...)
	}
	args = append(args, "-j"+strconv.Itoa(min(max(runtime.NumCPU()-1, 1), 8)))
	fmt.Fprintln(log, "scons", strings.Join(args, " "))
	if err := compileWeb(ctx, tools, source, args, log); err != nil {
		return "", fmt.Errorf("SCons 编译失败：%w", err)
	}
	build.stage(log, "正在检查并输出模板")
	bundle := filepath.Join(source, "bin", "godot.web."+plan.Target+".wasm32.zip")
	if plan.Format == "minigame" {
		return packageMinigame(ctx, tools, source, plan, log)
	}
	if err := validateWebTemplate(bundle); err != nil {
		return "", err
	}
	return publishWebTemplate(bundle, plan)
}

func (build *templateBuild) prepareSource(ctx context.Context, cache string, plan buildRequest, log io.Writer) (string, error) {
	buildRoot := filepath.Join(cache, "web-builds")
	identity := strings.TrimSuffix(plan.Version, ".stable") + "-stable"
	if plan.Format == "minigame" {
		identity = minigameProfile.Versions[plan.Version].Commit
	}
	keyParts := []string{plan.Version, plan.Target, plan.SDK}
	if plan.SDKPath != "" {
		keyParts = append(keyParts, plan.SDKPath)
	}
	if plan.Format == "minigame" {
		keyParts = append(keyParts, plan.Format, identity)
		keyParts = append(keyParts, minigameBuildOptions()...)
	}
	key := sha256.Sum256([]byte(strings.Join(append(keyParts, plan.Options...), "\n")))
	destination := filepath.Join(buildRoot, fmt.Sprintf("%s-%x", plan.Version, key[:8]))
	if info, err := os.Stat(filepath.Join(destination, "SConstruct")); err == nil && info.Mode().IsRegular() {
		build.stage(log, "正在使用缓存源码")
		return destination, nil
	}
	if err := os.MkdirAll(buildRoot, 0700); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(buildRoot, ".source-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	archive, err := godotSourceArchive(ctx, cache, identity, func() {
		build.stage(log, "正在下载 Godot "+plan.Version+" 源码")
	})
	if err != nil {
		return "", err
	}
	build.stage(log, "正在解压 Godot 源码")
	if err := extractArchive(ctx, archive, stage); err != nil {
		return "", fmt.Errorf("解压 Godot 源码失败：%w", err)
	}
	extracted := filepath.Join(stage, "godot-"+identity)
	if _, err := os.Stat(filepath.Join(extracted, "SConstruct")); err != nil {
		return "", fmt.Errorf("下载的 Godot 源码缺少 SConstruct：%w", err)
	}
	if err := os.Rename(extracted, destination); err != nil {
		return "", err
	}
	return destination, nil
}

func godotSourceArchive(ctx context.Context, cache, tag string, onDownload func()) (string, error) {
	directory := filepath.Join(cache, "godot-sources")
	archive := filepath.Join(directory, tag+".tar.gz")
	if info, err := os.Stat(archive); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
		return archive, nil
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", err
	}
	onDownload()
	ref := tag
	if strings.HasSuffix(tag, "-stable") {
		ref = "refs/tags/" + tag
	}
	client := http.Client{Timeout: 10 * time.Minute}
	file, err := os.CreateTemp(directory, ".download-")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	sourceURL := "https://codeload.github.com/godotengine/godot/tar.gz/" + ref
	var downloadErr error
	for _, source := range downloadCandidates(sourceURL, []string{"https://gh-proxy.com/" + sourceURL}) {
		if err := file.Truncate(0); err != nil {
			file.Close()
			return "", err
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			file.Close()
			return "", err
		}
		downloadErr = downloadSourceArchive(ctx, client, source, file)
		if downloadErr == nil {
			break
		}
		if ctx.Err() != nil {
			file.Close()
			return "", ctx.Err()
		}
	}
	closeErr := file.Close()
	if downloadErr != nil {
		return "", fmt.Errorf("下载 Godot 源码失败：%w", downloadErr)
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err := os.Rename(file.Name(), archive); err != nil {
		return "", err
	}
	return archive, nil
}

func downloadSourceArchive(ctx context.Context, client http.Client, source string, file *os.File) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", response.StatusCode)
	}
	_, err = io.Copy(file, response.Body)
	return err
}

func compileWeb(ctx context.Context, tools bundledToolchain, source string, args []string, log io.Writer) error {
	// Godot adds this directory to the compiler's include path. Use the same
	// sysroot for Emscripten itself so libc and libc++ headers keep their order.
	tools.cache = filepath.Join(filepath.Dir(tools.emcc()), "cache")
	config, err := tools.emscriptenConfig()
	if err != nil {
		return err
	}
	defer os.Remove(config)
	path := strings.Join([]string{
		filepath.Dir(tools.python), filepath.Dir(tools.emcc()), filepath.Dir(tools.node),
		filepath.Join(tools.sdk, "upstream", "bin"), os.Getenv("PATH"),
	}, string(os.PathListSeparator))
	cmd := exec.CommandContext(ctx, tools.python, append([]string{"-IBu", "-X", "utf8", tools.scons}, args...)...)
	cmd.Dir = source
	cmd.Env = cleanToolEnvironment("PATH="+path, "EM_CONFIG="+config, "EM_CACHE="+tools.cache,
		"EMSDK_PYTHON="+tools.python, "PYTHONIOENCODING=utf-8", "PYTHONUNBUFFERED=1")
	cmd.Stdout, cmd.Stderr = log, log
	hideToolWindow(cmd)
	return cmd.Run()
}

func validateWebTemplate(path string) error {
	bundle, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("无法读取 Web 模板：%w", err)
	}
	defer bundle.Close()
	required := map[string]bool{"godot.js": false, "godot.wasm": false}
	for _, file := range bundle.File {
		if _, ok := required[file.Name]; !ok || file.UncompressedSize64 == 0 {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			return err
		}
		_, err = io.Copy(io.Discard, reader)
		reader.Close()
		if err != nil {
			return fmt.Errorf("模板文件 %s 校验失败：%w", file.Name, err)
		}
		required[file.Name] = true
	}
	for name, present := range required {
		if !present {
			return fmt.Errorf("模板 ZIP 缺少 %s", name)
		}
	}
	return nil
}

func publishWebTemplate(source string, plan buildRequest) (string, error) {
	target := strings.TrimPrefix(plan.Target, "template_")
	return publishTemplate(source, plan.Output, "Godot-"+plan.Version+"-web-"+target+"-", "web_"+target+".zip")
}

func publishTemplate(source, output, prefix, filename string) (string, error) {
	dest, err := os.MkdirTemp(output, prefix)
	if err != nil {
		return "", err
	}
	defer os.Remove(dest) // Remove only an empty output directory on failure.
	input, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer input.Close()
	file, err := os.CreateTemp(dest, ".template-")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	_, copyErr := io.Copy(file, input)
	closeErr := file.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	result := filepath.Join(dest, filename)
	if err := os.Rename(file.Name(), result); err != nil {
		return "", err
	}
	return result, nil
}
