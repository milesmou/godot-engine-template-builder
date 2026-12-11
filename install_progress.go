package main

import (
	"io"
	"sync"
	"time"
)

type installationProgress struct {
	Phase          string `json:"phase"`
	Tool           string `json:"tool"`
	Downloaded     int64  `json:"downloaded"`
	Total          int64  `json:"total"`
	BytesPerSecond int64  `json:"bytesPerSecond"`
}

type installProgressTracker struct {
	mu          sync.Mutex
	progress    installationProgress
	sampleTime  time.Time
	sampleBytes int64
	lastWrite   time.Time
}

var toolInstallProgress installProgressTracker

func (*Desktop) ToolchainInstallProgress() installationProgress {
	return toolInstallProgress.snapshot()
}

func (tracker *installProgressTracker) snapshot() installationProgress {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	progress := tracker.progress
	if time.Since(tracker.lastWrite) > 2*time.Second {
		progress.BytesPerSecond = 0
	}
	return progress
}

func (tracker *installProgressTracker) set(phase, tool string, downloaded, total int64) {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	tracker.progress = installationProgress{Phase: phase, Tool: tool, Downloaded: downloaded, Total: total}
	tracker.sampleTime = time.Now()
	tracker.sampleBytes = downloaded
	tracker.lastWrite = time.Time{}
}

func (tracker *installProgressTracker) add(bytes int64) {
	now := time.Now()
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	tracker.progress.Downloaded += bytes
	tracker.lastWrite = now
	if elapsed := now.Sub(tracker.sampleTime); elapsed >= 500*time.Millisecond {
		tracker.progress.BytesPerSecond = int64(float64(tracker.progress.Downloaded-tracker.sampleBytes) / elapsed.Seconds())
		tracker.sampleTime = now
		tracker.sampleBytes = tracker.progress.Downloaded
	}
}

type downloadProgressWriter struct {
	destination io.Writer
	tracker     *installProgressTracker
}

func (writer downloadProgressWriter) Write(data []byte) (int, error) {
	count, err := writer.destination.Write(data)
	if count > 0 {
		writer.tracker.add(int64(count))
	}
	return count, err
}
