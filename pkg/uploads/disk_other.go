//go:build !unix

package uploads

import "math"

// freeSpace can't be measured here, so nothing is refused for space.
func freeSpace(string) (int64, error) { return math.MaxInt64, nil }

func sameDisk(string, string) bool { return false }

func writable(string) bool { return true }
