package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPowerEvidence(t *testing.T) {
	t.Parallel()
	var report strings.Builder
	clock := int64(1780000000000)
	for i := 0; i <= 18; i++ {
		code, cost, delay := 0, 0, 6000
		switch {
		case i == 0:
			delay = 20000
		case i == 1:
			delay = 120000
		case i < 10:
			code, cost = -1, 2400
		case i == 13:
			code, cost = 0, 9100
		case i < 18:
			code, cost = 1, 3200
		}
		fmt.Fprintf(&report, "host TRIP sample=%d time=%d mv=4100 level=25000 code=%d ms=%d\n", i, clock, code, cost)
		clock += int64(cost + delay + 500)
	}
	valid := report.String()
	rows, err := powerSamples(valid)
	require.NoError(t, err)
	require.Equal(t, 3200, rows[17].cost)
	require.Equal(t, 0, rows[13].code)
	require.Equal(t, 1, rows[14].code)
	for _, bad := range []string{
		"", valid + valid,
		strings.Replace(valid, "ms=9100", "ms=3000", 1),
		strings.Replace(valid, "sample=18", "sample=17", 1),
		strings.Replace(valid, "code=1", "code=-1", 1),
		strings.Replace(valid, "ms=2400", "ms=0", 1),
		strings.Replace(valid, "level=25000", "level=-1", 1),
		strings.Replace(valid, "time=1780000000000", "time=1780000010000", 1),
	} {
		_, err = powerSamples(bad)
		require.Error(t, err)
	}
}

func TestA4PowerCapture(t *testing.T) {
	t.Parallel()
	path := os.Getenv("SHISHO_A4_POWER_LOG")
	if path == "" {
		t.Skip("requires a completed battery-only trial")
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	rows, err := powerSamples(string(data))
	require.NoError(t, err)
	for _, phase := range []struct {
		name       string
		start, end int
	}{{"sleep", 1, 2}, {"absent", 2, 10}, {"join", 10, 18}} {
		a, b := rows[phase.start], rows[phase.end]
		sum, count := 0, 0
		for _, r := range rows[phase.start:phase.end] {
			if phase.name == "join" && r.code == 0 {
				t.Logf("join timed out after %dms", r.cost)
				continue
			}
			count++
			sum += r.cost
		}
		require.Positive(t, count)
		t.Logf("%s elapsed=%dms expected results=%d/%d mean excluding timeouts=%.1fms gauge=%d to %d mV raw SOC=%d to %d", phase.name, b.clock-a.clock, count, phase.end-phase.start, float64(sum)/float64(count), a.mv, b.mv, a.level, b.level)
	}
}

type powerPoint struct {
	clock                 int64
	mv, level, code, cost int
}

func samples(report string, size int) ([]powerPoint, error) {
	rows := make([]powerPoint, 0, size)
	for line := range strings.SplitSeq(report, "\n") {
		_, text, ok := strings.Cut(line, "TRIP sample=")
		if !ok {
			continue
		}
		n := len(rows)
		var index int
		var r powerPoint
		_, err := fmt.Sscanf(text, "%d time=%d mv=%d level=%d code=%d ms=%d", &index, &r.clock, &r.mv, &r.level, &r.code, &r.cost)
		if err != nil || index != n || n >= size || r.clock <= 0 || r.mv < 2500 || r.mv > 4500 || r.level < 0 || r.level > 100*256 {
			return rows, fmt.Errorf("invalid power sample %d", n)
		}
		rows = append(rows, r)
	}
	if len(rows) != size {
		return nil, fmt.Errorf("incomplete battery run with %d samples", len(rows))
	}
	return rows, nil
}

// Each point precedes the radio work. The next timestamp includes that work,
// the programmed sleep interval, boot, and a short rest before sampling.
func powerSamples(report string) ([]powerPoint, error) {
	rows, err := samples(report, 19)
	if err != nil {
		return nil, err
	}
	for n, r := range rows {
		want := 0
		if n >= 2 && n < 10 {
			want = -1
		}
		if n >= 10 && n < 18 {
			want = 1
		}
		// A fully observed timeout is a valid measurement, but never a join.
		timedOut := want == 1 && r.code == 0 && r.cost >= 9000 && r.cost <= 12000
		if (r.code != want && !timedOut) || (want == 0 && r.cost != 0) || (want != 0 && r.cost <= 0) {
			return rows, fmt.Errorf("unexpected radio result at sample %d", n)
		}
		if n > 0 {
			delay := int64(6000)
			switch n {
			case 1:
				delay = 20000
			case 2:
				delay = 120000
			}
			elapsed := r.clock - rows[n-1].clock - int64(rows[n-1].cost)
			if elapsed < delay-500 || elapsed > delay+3000 {
				return rows, fmt.Errorf("unexpected wake interval at sample %d: %dms", n, elapsed)
			}
		}
	}
	return rows, nil
}

func nightDelta(report string, pending bool) (int, error) {
	minutes := []int64{0, 480}
	if pending {
		minutes = []int64{0, 15, 45, 105, 225, 345, 465, 480}
	}
	rows, err := samples(report, len(minutes)+1)
	if err != nil {
		return 0, err
	}
	start := rows[1]
	settle := start.clock - rows[0].clock
	if settle < 19500 || settle > 23000 || rows[0].code != 0 || rows[0].cost != 0 || start.level > 90*256 || start.level <= 25*256 {
		return 0, errors.New("invalid overnight baseline")
	}
	for i, minute := range minutes {
		r := rows[i+1]
		drift := r.clock - start.clock - minute*60000
		if drift < -3000 || drift > 3000 || r.level <= 15*256 {
			return 0, fmt.Errorf("invalid overnight wake %d", i)
		}
		if pending && minute < 480 {
			if r.code != -1 || r.cost <= 0 {
				return 0, fmt.Errorf("missing absent network attempt at minute %d", minute)
			}
		} else if r.code != 0 || r.cost != 0 {
			return 0, fmt.Errorf("unexpected radio use at minute %d", minute)
		}
	}
	return start.level - rows[len(rows)-1].level, nil
}

func TestNightEvidence(t *testing.T) {
	t.Parallel()
	for _, pending := range []bool{false, true} {
		minutes := []int{0, 480}
		if pending {
			minutes = []int{0, 15, 45, 105, 225, 345, 465, 480}
		}
		var log strings.Builder
		fmt.Fprintln(&log, "TRIP sample=0 time=5000 mv=3900 level=18100 code=0 ms=0")
		for i, m := range minutes {
			code, cost := 0, 0
			if pending && m != 480 {
				code, cost = -1, 2456
			}
			fmt.Fprintf(&log, "TRIP sample=%d time=%d mv=3900 level=%d code=%d ms=%d\n", i+1, 26000+m*60000, 18000-m, code, cost)
		}
		report := log.String()
		delta, err := nightDelta(report, pending)
		require.NoError(t, err)
		require.Equal(t, 480, delta)
		_, err = nightDelta(report, !pending)
		require.Error(t, err)
		for _, bad := range []string{report + report, strings.Replace(report, "time=28826000", "time=28816000", 1), strings.Replace(report, "level=18000", "level=25600", 1)} {
			_, err = nightDelta(bad, pending)
			require.Error(t, err)
		}
	}
}

func TestA4NightCaptures(t *testing.T) {
	t.Parallel()
	idle, retry := os.Getenv("SHISHO_A4_NIGHT_IDLE"), os.Getenv("SHISHO_A4_NIGHT_RETRY")
	if idle == "" && retry == "" {
		t.Skip("requires two matched eight-hour battery captures")
	}
	measure := func(name string, pending bool) int {
		log, err := os.ReadFile(name)
		require.NoError(t, err)
		delta, err := nightDelta(string(log), pending)
		require.NoError(t, err)
		return delta
	}
	base, withRetries := measure(idle, false), measure(retry, true)
	t.Logf("Eight-hour gauge drop in percentage points: idle %.3f, with retries %.3f, difference %+.3f", float64(base)/256, float64(withRetries)/256, float64(withRetries-base)/256)
}
