package lua

import "math/bits"

const maximumArrayBits = 24
const maximumArraySlots = 1 << maximumArrayBits

// firstHashSize is the least a hash part has, so that a table filled key by key is not rebuilt
// for each of its first keys.
const firstHashSize = 8

func hashCapacity(count int) int {
	if count == 0 {
		return 0
	}
	size := firstHashSize
	for count*4 >= size*3 {
		size *= 2
	}
	return size
}

// Histogram buckets end at powers of two. Negative, zero, and large integer keys stay hashed.
func countArrayIndex(key Value, histogram *[maximumArrayBits + 1]int) int {
	if key.Kind() != IntegerKind || key.payload-1 >= maximumArraySlots {
		return -1
	}
	exponent := bits.Len64(key.payload - 1)
	histogram[exponent]++
	return exponent
}

// Array slots hold one Value; hash slots hold two with occupancy below 75%. Therefore
// an array is worthwhile at 3/8 density. Once present, keep/grow it down to 1/4 density
// to avoid allocating a succession of small overflow hashes between array doublings.
// This hysteresis avoids repeatedly chasing rounded capacity savings. No per-table
// density counters burden writes or collection.
func (table *tableObject) partitionSizes(incoming Value) (int, int, int) {
	var histogram [maximumArrayBits + 1]int
	largest := countArrayIndex(incoming, &histogram)
	count := int(table.entries.live) + 1
	for exponent, start := 0, 0; start < len(table.array); exponent++ {
		end := min(1<<exponent, len(table.array))
		present := 0
		for _, value := range table.array[start:end] {
			if value.Kind() != NilKind {
				present++
			}
		}
		if present != 0 {
			histogram[exponent] += present
			count += present
			largest = max(largest, exponent)
		}
		start = end
	}
	for _, entry := range table.entries.slots {
		if entry.value.Kind() != NilKind {
			largest = max(largest, countArrayIndex(entry.key, &histogram))
		}
	}
	arraySize, arrayCount, selectedCount := 0, 0, 0
	for exponent := 0; exponent <= largest; exponent++ {
		arrayCount += histogram[exponent]
		size := 1 << exponent
		worthwhile := size*3 <= arrayCount*8
		if len(table.array) != 0 {
			worthwhile = size <= arrayCount*4
		}
		if worthwhile {
			arraySize, selectedCount = size, arrayCount
		}
	}
	if arraySize != 0 && arraySize < 8 {
		// Reserve eight slots only when they can hold the entire table. Small mixed
		// tables keep compact arrays instead of paying for unused space beside a hash.
		smallCount := histogram[0] + histogram[1] + histogram[2] + histogram[3]
		if smallCount == count {
			arraySize, selectedCount = 8, smallCount
		}
	}
	hashCount := count - selectedCount
	return arraySize, hashCapacity(hashCount), hashCount
}

// Only insertion can change layout. Updating or deleting entries, including weak collection,
// preserves slots so Next can resume after a deleted key. incoming is a new, non-nil key.
func (table *tableObject) repartition(incoming Value) {
	if table.entries.live == 0 && (incoming.Kind() != IntegerKind || incoming.payload-1 >= maximumArraySlots) {
		// The first non-array key needs no scan of a possibly preallocated array.
		table.entries = makeTableEntries(firstHashSize, table.entries.seed)
		return
	}
	arraySize, hashSize, hashCount := table.partitionSizes(incoming)
	previousArray, previousEntries := table.array, table.entries
	if arraySize != len(previousArray) {
		table.array = make([]Value, arraySize)
		copy(table.array, previousArray)
	}
	if arraySize >= len(previousArray) && incoming.Kind() == IntegerKind && incoming.payload-1 < uint64(arraySize) &&
		hashCount == int(previousEntries.live) && hashSize == len(previousEntries.slots) &&
		previousEntries.used == previousEntries.live {
		// Only the incoming key enters the array; no existing hash entry moves. Reuse
		// unchanged hash storage rather than copying it just to add an array element.
		return
	}
	table.entries = makeTableEntries(hashSize, previousEntries.seed)
	for index := arraySize; index < len(previousArray); index++ {
		value := previousArray[index]
		if value.Kind() != NilKind {
			table.entries.insert(Integer(int64(index+1)), value)
		}
	}
	for _, entry := range previousEntries.slots {
		if entry.value.Kind() != NilKind {
			table.place(entry.key, entry.value)
		}
	}
}

func (table *tableObject) place(key, value Value) {
	if slot := table.arraySlot(key); slot != nil {
		*slot = value
	} else {
		table.entries.insert(key, value)
	}
}
