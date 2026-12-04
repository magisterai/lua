package lua

import "math"

// Return a Lua border, not the number of entries. A border can lie in either partition.
// With holes there may be several valid answers; binary search preserves a present lower
// endpoint and an absent upper endpoint without assuming a contiguous sequence.
func (table *tableObject) length() int64 {
	lower, upper := int64(0), int64(len(table.array))
	if upper > 0 && table.array[upper-1].Kind() == NilKind {
		for upper-lower > 1 {
			middle := lower + (upper-lower)/2
			if table.array[middle-1].Kind() == NilKind {
				upper = middle
			} else {
				lower = middle
			}
		}
		return lower
	}
	// the probe doubles with a random low bit, as the reference's does. plain doubling finds
	// every key of a table whose keys are the powers of two, and reports a border near 2^62.
	lower, upper = upper, upper+1
	for random := table.entries.seed; table.get(Integer(upper)).Kind() != NilKind; random >>= 1 {
		lower = upper
		if upper == math.MaxInt64 {
			return upper
		}
		if upper > math.MaxInt64/2-1 {
			upper = math.MaxInt64
		} else {
			upper = upper*2 + int64(random&1)
		}
	}
	for upper-lower > 1 {
		middle := lower + (upper-lower)/2
		if table.get(Integer(middle)).Kind() == NilKind {
			upper = middle
		} else {
			lower = middle
		}
	}
	return lower
}
