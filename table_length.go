package lua

import "math"

// Return a Lua border, not the number of entries. A border can lie in either partition.
// With holes there may be several valid answers; binary search preserves a present lower
// endpoint and an absent upper endpoint without assuming a contiguous sequence.
func (table *tableObject) length() int64 {
	lower, upper := int64(0), int64(len(table.array))
	if upper > 0 && table.array[upper-1].Kind() == NilKind {
		// the last slot is empty, so a border lies below it, and every index tried here has a
		// slot after it. the hint is a border if its slot is filled and the next is not.
		if hint := int64(table.lengthHint); hint < upper && (hint == 0 || table.array[hint-1].Kind() != NilKind) {
			if table.array[hint].Kind() == NilKind {
				return hint
			}
			if table.array[hint+1].Kind() == NilKind {
				table.lengthHint = uint32(hint + 1)
				return hint + 1
			}
			lower = hint + 1
		}
		for upper-lower > 1 {
			middle := lower + (upper-lower)/2
			if table.array[middle-1].Kind() == NilKind {
				upper = middle
			} else {
				lower = middle
			}
		}
		if lower <= math.MaxUint32 {
			table.lengthHint = uint32(lower)
		}
		return lower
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
