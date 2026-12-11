package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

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
