package main

import (
	"slices"
	"testing"
)

func TestDownloadCandidatesPrioritizeMirrors(t *testing.T) {
	rawURL := "https://github.com/astral-sh/python-build-standalone/releases/download/v1/file.tar.gz"
	got := downloadCandidates(rawURL, []string{"https://mirror.example/python/file.tar.gz"})
	want := []string{
		"https://mirror.example/python/file.tar.gz",
		rawURL,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("unexpected candidates:\n got: %v\nwant: %v", got, want)
	}
}

func TestDownloadCandidatesUseSourceProxyBeforeOriginal(t *testing.T) {
	rawURL := "https://codeload.github.com/godotengine/godot/tar.gz/refs/tags/4.8-stable"
	got := downloadCandidates(rawURL, []string{"https://gh-proxy.com/" + rawURL})
	want := []string{"https://gh-proxy.com/" + rawURL, rawURL}
	if !slices.Equal(got, want) {
		t.Fatalf("unexpected candidates:\n got: %v\nwant: %v", got, want)
	}
}

func TestDownloadCandidatesLeaveNonGitHubURLsAlone(t *testing.T) {
	rawURL := "https://nodejs.org/dist/node.tar.gz"
	got := downloadCandidates(rawURL, nil)
	if !slices.Equal(got, []string{rawURL}) {
		t.Fatalf("unexpected candidates: %v", got)
	}
}
