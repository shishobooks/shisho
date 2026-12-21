package main

import (
	"os"
	"path/filepath"
	"sort"

	"github.com/pkg/errors"
)

// flowSeconds estimates each platform separately. Use the median of recent
// [Passed] times from that platform's CI logs, or a local estimate scaled
// against a similar flow until CI has timed it. Leave a platform at zero
// only when the flow doesn't run there.
var flowSeconds = map[string]struct{ ios, android float64 }{
	"access_change.yaml":                    {ios: 61.5, android: 42},
	"browse_offline.yaml":                   {ios: 123.5, android: 50.5},
	"download_and_play_offline.yaml":        {ios: 307.5, android: 146},
	"download_and_play_tracks_offline.yaml": {ios: 163.5, android: 77.5},
	"listen_offline.yaml":                   {ios: 258, android: 170.5},
	"listen_to_the_end.yaml":                {ios: 63.5, android: 28},
	"listen_to_the_end_tracks.yaml":         {ios: 71.5, android: 31.5},
	"media_controls.yaml":                   {android: 200.5},
	"pause_download.yaml":                   {ios: 135, android: 100},
	"read_and_reopen.yaml":                  {ios: 388.5, android: 211.5},
	"read_fixed_layout.yaml":                {ios: 81.5, android: 45.5},
	"reader_footnote.yaml":                  {ios: 209.5, android: 133},
	"reader_rapid_turns.yaml":               {ios: 275, android: 152.5},
	"reader_settings.yaml":                  {ios: 288.5, android: 156},
	"reading_record_offline.yaml":           {ios: 236, android: 114},
	"reading_stats_offline.yaml":            {ios: 287, android: 155.5},
	"server_addresses.yaml":                 {ios: 90, android: 55},
	"server_set_up_again.yaml":              {ios: 122, android: 54.5},
	"sign_out_sends_changes.yaml":           {ios: 263.5, android: 141.5},
	"sleep_timer_end_of_chapter.yaml":       {ios: 137, android: 76.5},
	"switch_accounts.yaml":                  {ios: 243, android: 194.5},
}

func platformSeconds(platform string) map[string]float64 {
	seconds := make(map[string]float64, len(flowSeconds))
	for name, times := range flowSeconds {
		duration := times.ios
		if platform == "android" {
			duration = times.android
		}
		if duration > 0 {
			seconds[name] = duration
		}
	}
	return seconds
}

// topLevelFlows lists the flows in dir that Maestro runs: its .yaml and
// .yml files other than its config, not the subflows folder's.
func topLevelFlows(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	var flows []string
	for _, entry := range entries {
		name := entry.Name()
		ext := filepath.Ext(name)
		if !entry.IsDir() && (ext == ".yaml" || ext == ".yml") && name != "config.yaml" && name != "config.yml" {
			flows = append(flows, name)
		}
	}
	return flows, nil
}

// topLevelFlowPaths is topLevelFlows, as paths.
func topLevelFlowPaths(dir string) ([]string, error) {
	flows, err := topLevelFlows(dir)
	if err != nil {
		return nil, err
	}
	paths := make([]string, len(flows))
	for i, flow := range flows {
		paths[i] = filepath.Join(dir, flow)
	}
	return paths, nil
}

// shardFlows returns the flows shard index of total runs (1-based), packing
// the longest first onto the shard with the least time so far, so the
// shards finish at about the same time, and orders them shortest first.
// Every flow lands on exactly one shard.
func shardFlows(flows []string, index, total int, seconds map[string]float64) ([]string, error) {
	if total < 1 || index < 1 || index > total {
		return nil, errors.Errorf("shard %d of %d: want 1 to %d", index, total, total)
	}
	known := []float64{}
	for _, s := range seconds {
		known = append(known, s)
	}
	sort.Float64s(known)
	median := 60.0
	if len(known) > 0 {
		median = known[len(known)/2]
	}
	cost := func(flow string) float64 {
		if s, ok := seconds[flow]; ok {
			return s
		}
		return median
	}
	sorted := append([]string(nil), flows...)
	sort.Slice(sorted, func(i, j int) bool {
		if cost(sorted[i]) != cost(sorted[j]) {
			return cost(sorted[i]) > cost(sorted[j])
		}
		return sorted[i] < sorted[j]
	})
	load := make([]float64, total)
	var mine []string
	for _, flow := range sorted {
		least := 0
		for i := range load {
			if load[i] < load[least] {
				least = i
			}
		}
		load[least] += cost(flow)
		if least == index-1 {
			mine = append(mine, flow)
		}
	}
	// The shortest first: a cold runner's first flow is its slowest.
	for i, j := 0, len(mine)-1; i < j; i, j = i+1, j-1 {
		mine[i], mine[j] = mine[j], mine[i]
	}
	return mine, nil
}
