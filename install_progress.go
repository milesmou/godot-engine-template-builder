package main

import (
	"context"
	"errors"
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
	Source         string `json:"source"`
	SourceID       uint64 `json:"sourceID"`
	CanSwitch      bool   `json:"canSwitch"`
}

type installProgressTracker struct {
	mu           sync.Mutex
	progress     installationProgress
	sampleTime   time.Time
	sampleBytes  int64
	lastWrite    time.Time
	source       string
	sourceID     uint64
	cancelSource context.CancelCauseFunc
}

var toolInstallProgress installProgressTracker
var errSourceSwitched = errors.New("已切换下载源")

func (*Desktop) ToolchainInstallProgress() installationProgress {
	return toolInstallProgress.snapshot()
}

func (*Desktop) SwitchToolchainSource(sourceID uint64) bool {
	return toolInstallProgress.switchSource(sourceID)
}

func (tracker *installProgressTracker) switchSource(sourceID uint64) bool {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	if tracker.sourceID != sourceID || tracker.cancelSource == nil {
		return false
	}
	tracker.cancelSource(errSourceSwitched)
	tracker.cancelSource = nil
	return true
}

func (tracker *installProgressTracker) beginSource(source string, cancel context.CancelCauseFunc) {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	tracker.sourceID++
	tracker.source = source
	tracker.cancelSource = cancel
}

func (tracker *installProgressTracker) finishSource(ctx context.Context) bool {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	tracker.source = ""
	tracker.cancelSource = nil
	return context.Cause(ctx) == errSourceSwitched
}

func (tracker *installProgressTracker) snapshot() installationProgress {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	progress := tracker.progress
	progress.Source = tracker.source
	progress.SourceID = tracker.sourceID
	progress.CanSwitch = tracker.cancelSource != nil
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
