package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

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
