package tocpage

// Pick returns which of several readings of one table of contents page,
// each its lines in order, parses best, and whether that one is clear: at
// least three rows with page numbers that count up, none unreadable. Text
// recognition reads some layouts better one way and others another, so a
// client can read a page a second way when the first isn't clear. A tie
// keeps the earlier reading.
func Pick(candidates [][]Ordered) (int, bool) {
	best, bestScore := 0, 0.0
	for i, lines := range candidates {
		if s := score(Parse([][]Ordered{lines})); i == 0 || s > bestScore {
			best, bestScore = i, s
		}
	}
	return best, isClear(Parse([][]Ordered{candidates[best]}))
}

// score counts the longest run of page numbers that count up, less each of
// the other numbered rows, which are usually misreads or labels read as
// pages.
func score(rows []Row) float64 {
	numbers, run := countingUp(rows)
	return float64(run) - float64(numbers-run)
}

func isClear(rows []Row) bool {
	numbers, run := countingUp(rows)
	for _, row := range rows {
		if row.Unreadable {
			return false
		}
	}
	return numbers >= 3 && run == numbers
}

// countingUp returns how many rows have page numbers and the length of the
// longest run of them that never goes down.
func countingUp(rows []Row) (int, int) {
	var tails []int
	numbers := 0
	for _, row := range rows {
		// A noise row is dropped, so it says nothing about the reading.
		if row.Number == nil || row.Noise {
			continue
		}
		numbers++
		n := *row.Number
		i := 0
		for i < len(tails) && tails[i] <= n {
			i++
		}
		if i == len(tails) {
			tails = append(tails, n)
		} else {
			tails[i] = n
		}
	}
	return numbers, len(tails)
}
