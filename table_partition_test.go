package lua

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/magisterai/lua/internal/conformance"
)

func checkPartitionContents(test testing.TB, state *State, table Value, expected map[Value]Value) {
	test.Helper()
	seen := make(map[Value]bool, len(expected))
	key := Nil()
	for {
		next, value, found, err := state.Next(table, key)
		if err != nil {
			test.Fatal(err)
		}
		if !found {
			break
		}
		if seen[next] || expected[next] != value || value.Kind() == NilKind {
			test.Fatal("partition traversal differs from logical table")
		}
		seen[next], key = true, next
	}
	if len(seen) != len(expected) {
		test.Fatalf("traversed %d entries, want %d", len(seen), len(expected))
	}
	for key, value := range expected {
		requireGet(test, state, table, key, value)
	}
	length, err := state.TableLength(table)
	if err != nil || length < 0 {
		test.Fatal("invalid border")
	}
	if length > 0 && expected[Integer(length)].Kind() == NilKind {
		test.Fatal("border is absent")
	}
	if length < math.MaxInt64 && expected[Integer(length+1)].Kind() != NilKind {
		test.Fatal("border has a present successor")
	}
	object := &state.tables.find(table).value
	live := 0
	for _, entry := range object.entries.slots {
		if entry.value.Kind() != NilKind {
			live++
			if entry.key.Kind() == IntegerKind && entry.key.payload-1 < uint64(len(object.array)) {
				test.Fatal("integer key overlaps the array and hash partitions")
			}
		}
	}
	if live != int(object.entries.live) {
		test.Fatal("hash occupancy differs from live entries")
	}
}

func TestPartitionGrowthAndChurnAgainstMap(test *testing.T) {
	state := newTestState(test)
	table := newTestTable(test, state, 0)
	expected := make(map[Value]Value)
	random := rand.New(rand.NewPCG(23, 71))
	for iteration := 0; iteration < 16000; iteration++ {
		integer := int64(random.IntN(1024))
		switch iteration % 4 {
		case 1:
			integer *= 4
		case 2:
			integer = -integer
		case 3:
			integer += 1 << 53
		}
		key, value := Integer(integer), Integer(int64(iteration))
		if random.IntN(3) == 0 {
			value = Nil()
			delete(expected, key)
		} else {
			expected[key] = value
		}
		requireSet(test, state, table, key, value)
		if iteration%251 == 0 {
			checkPartitionContents(test, state, table, expected)
		}
	}
	checkPartitionContents(test, state, table, expected)
}

func TestPartitionDeletionPreservesTraversal(test *testing.T) {
	for _, stride := range []int{1, 2, 3, 4, 8, 64} {
		state := newTestState(test)
		table := fillPartitionTable(test, state, partitionKeys(stride, "Shuffled"))
		object := &state.tables.find(table).value
		arraySize, hashSize := len(object.array), len(object.entries.slots)
		seen, key := make(map[Value]bool), Nil()
		for {
			next, _, found, err := state.Next(table, key)
			if err != nil {
				test.Fatal(err)
			}
			if !found {
				break
			}
			if seen[next] {
				test.Fatal("deletion repeated an iteration key")
			}
			seen[next], key = true, next
			requireSet(test, state, table, next, Nil())
		}
		if len(seen) != partitionEntryCount || len(object.array) != arraySize || len(object.entries.slots) != hashSize {
			test.Fatal("deletion changed layout or skipped entries")
		}
	}
}

func TestPartitionPreservesWeakValues(test *testing.T) {
	state := newTestState(test)
	table := newTestTable(test, state, 0)
	retainTestValue(test, state, table)
	if err := state.SetWeakness(table, false, true); err != nil {
		test.Fatal(err)
	}
	survivor := newTestTable(test, state, 0)
	root := retainTestValue(test, state, survivor)
	for index := 1; index <= 1000; index++ {
		value := newTestTable(test, state, 0)
		if index == 1 {
			value = survivor
		}
		requireSet(test, state, table, Integer(int64(index*2)), value)
	}
	collectTestState(test, state)
	checkPartitionContents(test, state, table, map[Value]Value{Integer(2): survivor})
	if state.Objects().Tables != 2 {
		test.Fatal("weak array values retained unreachable objects")
	}
	root.Close()
	collectTestState(test, state)
	checkPartitionContents(test, state, table, map[Value]Value{})
	// A subsequent insertion may compact the empty partitions, without reviving weak values.
	requireSet(test, state, table, Integer(1<<20), Integer(7))
	collectTestState(test, state)
	checkPartitionContents(test, state, table, map[Value]Value{Integer(1 << 20): Integer(7)})
}

func TestPartitionKeepsNoncollectibleWeakKeysStrong(test *testing.T) {
	state := newTestState(test)
	table := newTestTable(test, state, 0)
	retainTestValue(test, state, table)
	if err := state.SetWeakness(table, true, false); err != nil {
		test.Fatal(err)
	}
	expected := make(map[Value]Value)
	for index := 1; index <= 100; index++ {
		key, value := Integer(int64(index*2)), newTestTable(test, state, 0)
		expected[key] = value
		requireSet(test, state, table, key, value)
	}
	collectTestState(test, state)
	checkPartitionContents(test, state, table, expected)
	if state.Objects().Tables != 101 {
		test.Fatal("integer weak keys failed to retain their values")
	}
}

func TestSmallMixedTableKeepsCompactArrayAndExistingHash(test *testing.T) {
	state := newTestState(test)
	table := newTestTable(test, state, 0)
	for _, name := range []string{"one", "two", "three", "four", "five"} {
		key, err := state.String(name)
		if err != nil {
			test.Fatal(err)
		}
		requireSet(test, state, table, key, Boolean(true))
	}
	object := &state.tables.find(table).value
	original := &object.entries.slots[0]
	requireSet(test, state, table, Integer(1), Integer(23))
	if len(object.array) != 1 || cap(object.array) != 1 || original != &object.entries.slots[0] {
		test.Fatal("adding an array key expanded or copied unrelated storage")
	}
	requireGet(test, state, table, Integer(1), Integer(23))
	if object.entries.live != 5 {
		test.Fatal("array growth lost hash entries")
	}
}

func TestNonArrayKeysPreserveInitialArrayCapacity(test *testing.T) {
	for _, key := range []Value{Integer(0), Integer(-1), Integer(math.MaxInt64)} {
		state := newTestState(test)
		table := newTestTable(test, state, 100)
		requireSet(test, state, table, key, Integer(7))
		if len(state.tables.find(table).value.array) != 100 {
			test.Fatal("non-array key discarded the array reservation")
		}
		requireGet(test, state, table, key, Integer(7))
	}
}

func TestLengthAcrossPartitionsAndIntegerLimit(test *testing.T) {
	// the probe takes its random bits from the seed; this one makes it double exactly, which is
	// the path that reaches the integer limit.
	table := tableObject{array: []Value{Integer(1)}, entries: makeTableEntries(128, 1<<63)}
	for index := int64(2); index > 0; index *= 2 {
		table.entries.insert(Integer(index), Boolean(true))
	}
	table.entries.insert(Integer(math.MaxInt64), Boolean(true))
	if table.length() != math.MaxInt64 {
		test.Fatal("border search overflowed")
	}
	table.entries.replace(table.entries.find(Integer(2)), Nil())
	if table.length() != 1 {
		test.Fatal("border search ignored missing successor")
	}
}

func TestReferencePartitionBorders(test *testing.T) {
	executable := conformance.ReferenceExecutable(test)
	for _, source := range []string{
		`local items={}; local index=1; while index<=200 do items[index*2]=index; index=index+1 end
		local border=#items; return (border==0 or items[border]~=nil) and items[border+1]==nil`,
		`local items={}; local index=200; while index>0 do items[index]=index; index=index-1 end
		index=2; while index<=200 do items[index]=nil; index=index+2 end
		local border=#items; return (border==0 or items[border]~=nil) and items[border+1]==nil`,
		`local items={}; local index=1; while index<=80 do items[index]=index; index=index+1 end
		items[1000000]=23; items[-1]=7; items.field=8
		local border=#items; return (border==0 or items[border]~=nil) and items[border+1]==nil`,
	} {
		state := newTestState(test)
		_, function := compileTestSource(test, state, source)
		values, err := state.Call(function, nil, nil)
		requireResults(test, values, []Value{Boolean(true)}, err)
		conformance.RequireReferenceOutput(test, executable, source, encodeResults(state, values))
	}
}

func FuzzTablePartitions(fuzz *testing.F) {
	fuzz.Add([]byte{0, 1, 0, 0, 2, 0, 1, 1, 0, 3, 0, 0})
	fuzz.Add([]byte{0, 255, 255, 2, 128, 1, 0, 0, 0, 0, 3, 1})
	fuzz.Fuzz(func(test *testing.T, operations []byte) {
		if len(operations) > 2048 {
			return
		}
		state := newTestState(test)
		table := newTestTable(test, state, 0)
		retainTestValue(test, state, table)
		expected := make(map[Value]Value)
		for offset := 0; offset+3 < len(operations); offset += 4 {
			integer := int64(operations[offset+1]) | int64(operations[offset+2])<<8
			if operations[offset+3]&1 != 0 {
				integer = -integer
			}
			key, supplied, value := Integer(integer), Integer(integer), Integer(int64(offset+1))
			if operations[offset+3]&2 != 0 {
				supplied = Float(float64(integer))
			}
			if operations[offset]&1 != 0 {
				delete(expected, key)
				value = Nil()
			} else {
				expected[key] = value
			}
			requireSet(test, state, table, supplied, value)
			if offset%128 == 0 {
				collectTestState(test, state)
				checkPartitionContents(test, state, table, expected)
			}
		}
		checkPartitionContents(test, state, table, expected)
	})
}
