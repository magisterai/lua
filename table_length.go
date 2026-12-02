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
	lower, upper = upper, upper+1
	for table.get(Integer(upper)).Kind() != NilKind {
		lower = upper
		if upper == math.MaxInt64 {
			return upper
		}
		if upper > math.MaxInt64/2 {
			upper = math.MaxInt64
		} else {
			upper *= 2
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
