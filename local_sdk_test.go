package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLocalSDKPaths(t *testing.T) {
	root := filepath.Join(t.TempDir(), "my sdk")
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	node := "node/22.16.0_64bit/bin/node" + ext
	for _, name := range []string{"upstream/emscripten/emcc.py", "upstream/bin/clang" + ext, "upstream/bin/wasm-opt" + ext, node, "upstream/emscripten/emscripten-version.txt"} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`"4.0.11-git"`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	tools, err := resolveTools(t.TempDir(), t.TempDir(), "4.0.11", root)
	if err != nil || tools.sdk != root || tools.node != filepath.Join(root, node) {
		t.Fatalf("%+v %v", tools, err)
	}
	if _, err := resolveTools("", "", "6.0.12", root); err == nil {
		t.Fatal("accepted changed version")
	}
	if _, err := inspectSDK(t.TempDir()); err == nil {
		t.Fatal("accepted incomplete SDK")
	}
	plan := buildRequest{Version: "4.6.stable", SDKPath: root, Output: t.TempDir(), Target: "template_release"}
	plan.Version = "4.8.stable"
	if plan.validate() == nil {
		t.Fatal("accepted mismatched local SDK")
	}
	plan.Version = "4.6.stable"
	if err := plan.validate(); err != nil {
		t.Fatal(err)
	}
}

// Set both variables to exercise the real SCons and emcc invocation.
func TestLocalSDKCompile(t *testing.T) {
	root, path := os.Getenv("TEST_TOOLCHAIN_ROOT"), os.Getenv("TEST_EMSDK_ROOT")
	if root == "" || path == "" {
		t.Skip("requires local SDK and Python/SCons")
	}
	sdk, err := inspectSDK(path)
	if err != nil {
		t.Fatal(err)
	}
	tools, err := resolveTools(root, t.TempDir(), sdk.Version, path)
	if err != nil {
		t.Fatal(err)
	}
	if status := checkToolchain(t.Context(), tools, sdk.Version); !status.Ready {
		t.Fatal(status.Detail)
	}
	dir := t.TempDir()
	for name, content := range map[string]string{"answer.c": "int main(void){return 0;}", "SConstruct": `import os
env = Environment(tools=[], ENV=os.environ)
env.Command("answer.js","answer.c","emcc $SOURCE -o $TARGET")
`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}

	if err := compileWeb(t.Context(), tools, dir, nil, os.Stdout); err != nil {
		t.Fatal(err)
	}
	if !regularFile(filepath.Join(dir, "answer.wasm")) {
		t.Fatal("missing wasm")
	}
}
