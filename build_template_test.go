package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestMinigameUsesReleaseAndSupportsExtraModuleCuts(t *testing.T) {
	plan := buildRequest{Version: "4.6.3.stable", Target: "template_release", Format: "minigame", Output: t.TempDir()}
	if err := plan.validate(); err != nil {
		t.Fatal(err)
	}
	plan.Options = []string{"disable_3d=yes"}
	if err := plan.validate(); err != nil {
		t.Fatal(err)
	}
	plan.Options = nil
	plan.Version = "4.8.stable"
	if err := plan.validate(); err != nil {
		t.Fatal(err)
	}
	plan.Version = "4.9.stable"
	if err := plan.validate(); err == nil {
		t.Fatal("accepted a version outside the plugin support matrix")
	}
}

func TestMinizipIsRequiredOnlyForMinigame(t *testing.T) {
	plan := buildRequest{
		Version: "4.6.3.stable",
		Target:  "template_release",
		Format:  "minigame",
		Output:  t.TempDir(),
		Options: []string{"minizip=no"},
	}
	if err := plan.validate(); err == nil {
		t.Fatal("Minigame accepted minizip=no")
	}
	if !slices.Contains(minigameBuildOptions(), "minizip=yes") {
		t.Fatal("Minigame build does not explicitly enable Minizip")
	}
	plan.Format = "web"
	if err := plan.validate(); err != nil {
		t.Fatalf("Web rejected minizip=no: %v", err)
	}
}

func TestMinigameManifestVersionIncludesPatch(t *testing.T) {
	for input, expected := range map[string]string{
		"4.8.stable": "4.8.0.stable", "4.6.3.stable": "4.6.3.stable",
	} {
		if actual := minigameManifestVersion(input); actual != expected {
			t.Errorf("%s: got %s, want %s", input, actual, expected)
		}
	}
}

func TestMinigameLongjmpPatchIsIdempotent(t *testing.T) {
	root := t.TempDir()
	web := filepath.Join(root, "platform", "web")
	if err := os.MkdirAll(web, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(web, "detect.py")
	if err := os.WriteFile(path, []byte("flag = \"SUPPORT_LONGJMP='wasm'\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := patchMinigameSource(root); err != nil {
			t.Fatal(err)
		}
	}
	result, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(result) != "flag = \"SUPPORT_LONGJMP='emscripten'\"\n" {
		t.Fatalf("unexpected patch: %q", result)
	}
}

func TestBuildPlanRejectsUnsupportedInputs(t *testing.T) {
	for _, plan := range []buildRequest{
		{Version: "4.8.stable", Target: "editor", Output: t.TempDir()},
		{Version: "4.9.stable", Target: "template_release", Output: t.TempDir()},
		{Version: "4.8.stable", Target: "template_release", Output: t.TempDir(), Options: []string{"profile=custom.py"}},
	} {
		if err := plan.validate(); err == nil {
			t.Errorf("accepted unsupported plan: %+v", plan)
		}
	}
}

func TestValidateAndPublishWebTemplate(t *testing.T) {
	out := t.TempDir()
	archive := filepath.Join(out, "candidate.zip")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	bundle := zip.NewWriter(file)
	for _, name := range []string{"godot.js", "godot.wasm"} {
		entry, err := bundle.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := bundle.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := validateWebTemplate(archive); err != nil {
		t.Fatal(err)
	}
	plan := buildRequest{Version: "4.6.stable", Target: "template_release", Output: out}
	first, err := publishWebTemplate(archive, plan)
	if err != nil {
		t.Fatal(err)
	}
	second, err := publishWebTemplate(archive, plan)
	if err != nil {
		t.Fatal(err)
	}
	if first == second || filepath.Base(first) != "web_release.zip" || filepath.Base(second) != "web_release.zip" {
		t.Fatalf("unexpected output paths: %s, %s", first, second)
	}
	for _, output := range []string{first, second} {
		if err := validateWebTemplate(output); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSDKSelection(t *testing.T) {
	for engine, want := range map[string]string{"4.6.stable": "4.0.11", "4.8.stable": "6.0.12"} {
		for _, format := range []string{"web", "minigame"} {
			plan := buildRequest{Version: engine, Format: format, Target: "template_release", Output: t.TempDir()}
			if err := plan.validate(); err != nil || plan.SDK != want {
				t.Fatalf("%s %s: SDK %q, err %v", format, engine, plan.SDK, err)
			}
		}
	}
}
