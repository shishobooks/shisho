package bookmatch

import "slices"

// Index finds which of many keys are Same as a key without comparing it
// with each: only keys sharing an identifier or a main title can be.
type Index struct {
	keys         []Key
	byIdentifier map[string][]int
	byMain       map[string][]int
}

// NewIndex indexes keys.
func NewIndex(keys []Key) *Index {
	x := &Index{keys: keys, byIdentifier: map[string][]int{}, byMain: map[string][]int{}}
	for i, key := range keys {
		for _, id := range key.identifiers {
			x.byIdentifier[id] = append(x.byIdentifier[id], i)
		}
		if key.byTitle() {
			x.byMain[key.title.main] = append(x.byMain[key.title.main], i)
		}
	}
	return x
}

// Same is the places, in order, of the indexed keys Same as key.
func (x *Index) Same(key Key) []int {
	var out []int
	for _, id := range key.identifiers {
		out = append(out, x.byIdentifier[id]...)
	}
	if key.byTitle() {
		for _, i := range x.byMain[key.title.main] {
			if key.sameTitleAndAuthor(x.keys[i]) {
				out = append(out, i)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
