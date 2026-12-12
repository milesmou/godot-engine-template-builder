package main

import "slices"

func downloadCandidates(primary string, mirrors []string) []string {
	var candidates []string
	add := func(candidate string) {
		if candidate != "" && !slices.Contains(candidates, candidate) {
			candidates = append(candidates, candidate)
		}
	}
	for _, mirror := range mirrors {
		add(mirror)
	}
	add(primary)
	return candidates
}
