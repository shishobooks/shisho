package mp3

import (
	"strings"

	"github.com/shishobooks/shisho/pkg/seriesnum"
)

// seriesInfo is a series name with an optional number or range.
type seriesInfo struct {
	series    string
	number    *float64
	numberEnd *float64
}

// series reads the tag's series: TXXX SERIES with its part, else the
// movement name and number (MVNM, MVIN), else a grouping (TIT1, GRP1)
// shaped like "Series #N".
func (t *id3v2Tag) series() seriesInfo {
	if name := t.userText("SERIES"); name != "" {
		info := seriesInfo{series: name}
		if part := t.userText("SERIES-PART", "SERIESNUMBER", "SERIES_PART"); part != "" {
			if start, end, ok := seriesnum.ParseRange(part); ok {
				info.number = &start
				info.numberEnd = end
			}
		}
		return info
	}
	if name := t.firstText("MVNM"); name != "" {
		info := seriesInfo{series: name}
		movement, _, _ := strings.Cut(t.firstText("MVIN"), "/")
		if start, end, ok := seriesnum.ParseRange(movement); ok {
			info.number = &start
			info.numberEnd = end
		}
		return info
	}
	for _, id := range []string{"TIT1", "GRP1"} {
		if grouping := t.firstText(id); grouping != "" {
			if series, start, end := seriesnum.ParseGrouping(grouping); series != "" {
				return seriesInfo{series: series, number: start, numberEnd: end}
			}
		}
	}
	return seriesInfo{}
}
