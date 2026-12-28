package reading

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func utcInstant(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	require.NoError(t, err)
	return parsed
}

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	require.NoError(t, err)
	return loc
}

// Santiago's clocks skip from 24:00 on 2027-09-04 to 01:00, so the day
// ends when they jump, not an hour after the Session began.
func TestSplitByDay_ADayThatSkipsMidnightEndsWhenTheClocksJump(t *testing.T) {
	t.Parallel()
	start := at(t, "America/Santiago", "2027-09-04 23:30")
	end := at(t, "America/Santiago", "2027-09-05 01:30")
	require.Equal(t, time.Hour, end.Sub(start))
	assert.Equal(t, []daySeconds{{Day: "2027-09-04", Seconds: 1800}, {Day: "2027-09-05", Seconds: 1800}},
		splitByDay(start, end, 3600, zone(t, "America/Santiago")))
}

// Samoa skipped 2011-12-30: December 29 ended at 10:00 UTC and the next
// day was December 31.
func TestSplitByDay_ASkippedDateGoesStraightToTheNext(t *testing.T) {
	t.Parallel()
	start := utcInstant(t, "2011-12-30T09:30:00Z")
	end := utcInstant(t, "2011-12-30T10:30:00Z")
	assert.Equal(t, []daySeconds{{Day: "2011-12-29", Seconds: 1800}, {Day: "2011-12-31", Seconds: 1800}},
		splitByDay(start, end, 3600, zone(t, "Pacific/Apia")))
	assert.Equal(t, []daySeconds{{Day: "2011-12-29", Seconds: 600}},
		splitByDay(utcInstant(t, "2011-12-29T22:00:00Z"), utcInstant(t, "2011-12-29T22:10:00Z"), 600, zone(t, "Pacific/Apia")),
		"a Session on the day before stays on it")
}

// Amman's clocks went back from 01:00 to 00:00 on 2021-10-29, so its
// midnight came twice: October 28 ended at the first.
func TestSplitByDay_ADayEndsAtTheFirstOfTwoMidnights(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []daySeconds{{Day: "2021-10-28", Seconds: 30}, {Day: "2021-10-29", Seconds: 30}},
		splitByDay(utcInstant(t, "2021-10-28T20:59:30Z"), utcInstant(t, "2021-10-28T21:00:30Z"), 60, zone(t, "Asia/Amman")))
}

// Shares are whole seconds that add up to the duration.
func TestSplitByDay_PartsAreWholeSecondsThatAddUp(t *testing.T) {
	t.Parallel()
	parts := splitByDay(at(t, "UTC", "2026-04-30 23:59"), at(t, "UTC", "2026-05-01 00:01"), 61, time.UTC)
	assert.Equal(t, []daySeconds{{Day: "2026-04-30", Seconds: 31}, {Day: "2026-05-01", Seconds: 30}}, parts)
}

// St. John's clocks went back from 00:01 to 23:01 the day before on
// 2010-11-07, so November 6 came back for an hour: a visit across that
// splits its time by the date at each instant.
func TestSplitByDay_ADateThatComesBackCountsAgain(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []daySeconds{{Day: "2010-11-06", Seconds: 60}, {Day: "2010-11-07", Seconds: 60}},
		splitByDay(utcInstant(t, "2010-11-07T02:29:30Z"), utcInstant(t, "2010-11-07T02:31:30Z"), 120, zone(t, "America/St_Johns")))
}

// A Session with no time lands on the day it started, not on every day
// its span touched.
func TestSplitByDay_NoTimeLandsOnTheDayItStarted(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []daySeconds{{Day: "2026-04-30", Seconds: 0}},
		splitByDay(at(t, "UTC", "2026-04-30 23:59"), at(t, "UTC", "2026-05-01 00:01"), 0, time.UTC))
}
