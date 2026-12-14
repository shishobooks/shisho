// Package natsort orders strings naturally, as a file browser lists names:
// runs of digits compare by value, so "page2" comes before "page10".
package natsort

import (
	"cmp"
	"strings"
)

// Compare orders a and b naturally by alternating non-digit and digit runs:
// digit runs compare numerically, non-digit runs compare byte-wise, so case
// matters. This orders names with several numbers by all of them, e.g.
// "Foo 365 - c001 - p000.jpg" < "Foo 365 - c001 - p001.jpg". Names that
// differ only in leading zeros ("p01" and "p1") fall back to byte order, so
// the order is total and never depends on the input's order.
func Compare(a, b string) int {
	if c := compareRuns(a, b); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

// CompareFold is Compare ignoring case: names that differ only in case
// ("Part 1" and "part 1") fall back to byte order, after leading zeros do.
func CompareFold(a, b string) int {
	la, lb := strings.ToLower(a), strings.ToLower(b)
	if c := compareRuns(la, lb); c != 0 {
		return c
	}
	if c := strings.Compare(la, lb); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

// compareRuns compares a and b run by run, reporting 0 when they differ
// at most in their digit runs' leading zeros.
func compareRuns(a, b string) int {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if isDigit(a[i]) && isDigit(b[j]) {
			aStart := i
			for i < len(a) && isDigit(a[i]) {
				i++
			}
			bStart := j
			for j < len(b) && isDigit(b[j]) {
				j++
			}
			aNum := strings.TrimLeft(a[aStart:i], "0")
			bNum := strings.TrimLeft(b[bStart:j], "0")
			if len(aNum) != len(bNum) {
				return cmp.Compare(len(aNum), len(bNum))
			}
			if c := strings.Compare(aNum, bNum); c != 0 {
				return c
			}
			continue
		}

		if a[i] != b[j] {
			return cmp.Compare(a[i], b[j])
		}
		i++
		j++
	}
	return cmp.Compare(len(a)-i, len(b)-j)
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}
