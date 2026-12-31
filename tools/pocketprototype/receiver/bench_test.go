package main

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBenchEvidence(t *testing.T) {
	t.Parallel()
	const capture = `time last_timer_ms=0 trial=00000000 pending=0 attempts=0 timer_wakes=0 last_ms=0 min_internal=80000
time bench=1 sleep_ms=0 result=-1 elapsed_ms=2100
time bench=2 sleep_ms=10300 result=-1 elapsed_ms=2200
time bench=3 sleep_ms=20300 result=503 elapsed_ms=100
time bench=4 sleep_ms=40300 result=204 elapsed_ms=50
time last_timer_ms=40300 trial=12345678 pending=0 attempts=4 timer_wakes=3 last_ms=50 min_internal=80000
`
	require.NoError(t, checkBench(capture))
	for _, replace := range [][2]string{
		{"bench=2", "bench=1"}, {"result=-1", "result=0"}, {"result=503", "result=204"},
		{"result=204", "result=503"}, {"sleep_ms=20300", "sleep_ms=300"},
		{"timer_wakes=3", "timer_wakes=0"}, {"pending=0 attempts=4", "pending=1 attempts=4"},
		{"trial=12345678", "trial=00000000"}, {"last_timer_ms=40300", "last_timer_ms=0"},
	} {
		require.Error(t, checkBench(strings.Replace(capture, replace[0], replace[1], 1)))
	}
	require.Error(t, checkBench(capture+capture))
	require.Error(t, checkBench(""))
}

func TestA4BenchCapture(t *testing.T) {
	t.Parallel()
	file := os.Getenv("SHISHO_A4_BENCH_LOG")
	if file == "" {
		t.Skip("requires a private serial log from one bounded A4 bench run")
	}
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	require.NoError(t, checkBench(string(data)))
}

// USB disappears during deep sleep. Only the retained report at the end
// demonstrates each individual attempt. Allow boot time in the timer reading.
func checkBench(capture string) error {
	expected := [...]int{-1, -1, 503, 204}
	waits := [...]int{0, 10000, 20000, 40000}
	var seen, slept, elapsed int
	var done bool
	for line := range strings.SplitSeq(capture, "\n") {
		if at := strings.Index(line, "bench="); at >= 0 {
			var n, result int
			_, err := fmt.Sscanf(line[at:], "bench=%d sleep_ms=%d result=%d elapsed_ms=%d", &n, &slept, &result, &elapsed)
			if err != nil || seen == len(expected) || n != seen+1 || result != expected[seen] || elapsed < 0 ||
				slept < waits[seen]-500 || slept > waits[seen]+3000 || seen == 0 && slept != 0 {
				return fmt.Errorf("unexpected A4 attempt %d", seen+1)
			}
			seen++
		}
		if at := strings.Index(line, "last_timer_ms="); at >= 0 && seen > 0 {
			var last, pending, attempts, wakes, duration int
			var trial uint32
			_, err := fmt.Sscanf(line[at:], "last_timer_ms=%d trial=%x pending=%d attempts=%d timer_wakes=%d last_ms=%d",
				&last, &trial, &pending, &attempts, &wakes, &duration)
			if err != nil || done || seen != len(expected) || trial == 0 || last != slept || pending != 0 ||
				attempts != seen || wakes != seen-1 || duration != elapsed {
				return fmt.Errorf("inconsistent A4 trial after %d attempts", seen)
			}
			done = true
		}
	}
	if !done {
		return fmt.Errorf("missing A4 trial report after %d attempts", seen)
	}
	return nil
}
