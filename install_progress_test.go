package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestSwitchToolchainSource(t *testing.T) {
	defer toolInstallProgress.set("", "", 0, 0)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	file, err := os.CreateTemp(t.TempDir(), "download")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	mirror := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Content-Length", "10")
		fmt.Fprint(response, "partial")
		response.(http.Flusher).Flush()
		<-request.Context().Done()
	}))
	t.Cleanup(mirror.Close)
	const payload = "complete"
	fallbackProgress := make(chan installationProgress, 1)
	fallback := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Range") != "" {
			t.Error("switching sources must restart the download")
		}
		fallbackProgress <- toolInstallProgress.snapshot()
		fmt.Fprint(response, payload)
	}))
	t.Cleanup(fallback.Close)
	asset := toolAsset{url: fallback.URL, mirrors: []string{mirror.URL}, sha256: fmt.Sprintf("%x", sha256.Sum256([]byte(payload)))}
	done := make(chan error, 1)
	go func() { done <- downloadTool(ctx, "SCons", asset, file) }()
	var progress installationProgress
	for progress.Downloaded == 0 && ctx.Err() == nil {
		progress = toolInstallProgress.snapshot()
		time.Sleep(5 * time.Millisecond)
	}
	if progress.Downloaded == 0 || progress.Source != mirror.Listener.Addr().String() || !progress.CanSwitch {
		t.Errorf("incorrect mirror progress: %+v", progress)
	}
	desktop := &Desktop{}
	if !desktop.SwitchToolchainSource(progress.SourceID) || desktop.SwitchToolchainSource(progress.SourceID) {
		t.Error("only the first switch request for the active mirror should succeed")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var switchProgress installationProgress
	select {
	case switchProgress = <-fallbackProgress:
	default:
		t.Fatal("fallback was not requested")
	}
	if switchProgress.Source != fallback.Listener.Addr().String() || switchProgress.CanSwitch || switchProgress.SourceID == progress.SourceID {
		t.Fatalf("incorrect fallback progress: %+v", switchProgress)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if contents, err := io.ReadAll(file); err != nil || string(contents) != payload {
		t.Fatalf("unexpected archive contents %q, error %v", contents, err)
	}
}

func TestResumedDownloadProgress(t *testing.T) {
	defer toolInstallProgress.set("", "", 0, 0)
	file, err := os.CreateTemp(t.TempDir(), "download")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString("1234"); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Range") != "bytes=4-" {
			response.WriteHeader(http.StatusBadRequest)
			return
		}
		response.Header().Set("Content-Range", "bytes 4-9/10")
		response.WriteHeader(http.StatusPartialContent)
		fmt.Fprint(response, "567")
		response.(http.Flusher).Flush()
		time.Sleep(550 * time.Millisecond)
		fmt.Fprint(response, "890")
	}))
	defer server.Close()

	if err := downloadToolAttempt(t.Context(), server.Client(), "Emscripten", server.URL, file); err != nil {
		t.Fatal(err)
	}
	progress := toolInstallProgress.snapshot()
	if progress.Phase != "downloading" || progress.Tool != "Emscripten" ||
		progress.Downloaded != 10 || progress.Total != 10 || progress.BytesPerSecond <= 0 {
		t.Fatalf("unexpected progress: %+v", progress)
	}
}

func TestStoppedDownloadSpeedDecays(t *testing.T) {
	var tracker installProgressTracker
	tracker.set("downloading", "Python", 0, 1024)
	tracker.sampleTime = time.Now().Add(-time.Second)
	tracker.add(512)
	if progress := tracker.snapshot(); progress.BytesPerSecond <= 0 {
		t.Fatalf("expected a nonzero speed: %+v", progress)
	}
	tracker.lastWrite = time.Now().Add(-3 * time.Second)
	if progress := tracker.snapshot(); progress.BytesPerSecond != 0 || progress.Downloaded != 512 {
		t.Fatalf("expected an idle download with retained progress: %+v", progress)
	}
}
