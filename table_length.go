package lua

import "math"

// Return a Lua border, not the number of entries. A border can lie in either partition.
// With holes there may be several valid answers; binary search preserves a present lower
// endpoint and an absent upper endpoint without assuming a contiguous sequence.
func (table *tableObject) length() int64 {
	lower, upper := int64(0), int64(len(table.array))
	if upper > 0 {
		// the search starts at the border last found, as the reference's does, and not at the
		// end: a table with holes has several borders, and which of them is found shows.
		const vicinity = 4
		limit := min(max(int64(table.lengthHint), 1), upper)
		if table.array[limit-1].Kind() == NilKind {
			// a border lies below. it is looked for next to the hint, then by halving.
			for step := 0; step < vicinity && limit > 1; step++ {
				if limit--; table.array[limit-1].Kind() != NilKind {
					return table.border(limit)
				}
			}
			return table.border(table.borderBetween(0, limit))
		}
		for step := 0; step < vicinity && limit < upper; step++ {
			if limit++; table.array[limit-1].Kind() == NilKind {
				return table.border(limit - 1)
			}
		}
		if table.array[upper-1].Kind() == NilKind {
			return table.border(table.borderBetween(limit, upper))
		}
		table.border(upper)
	}
	if len(table.entries.slots) == 0 {
		// nothing is hashed, so nothing lies past the array part.
		return upper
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

// border remembers a border found inside the array part, and returns it.
func (table *tableObject) border(found int64) int64 {
	if found <= math.MaxUint32 {
		table.lengthHint = uint32(found)
	}
	return found
}

// borderBetween halves the way to a border of the array part between an index that is zero or
// holds a value and one that holds none.
func (table *tableObject) borderBetween(lower, upper int64) int64 {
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
