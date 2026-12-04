package lua

import (
	"errors"
	"math/rand/v2"
	"testing"
)

func TestHashTableAgainstMap(test *testing.T) {
	table := tableObject{entries: tableEntries{seed: 17}}
	expected := make(map[Value]Value)
	random := rand.New(rand.NewPCG(1, 2))
	for iteration := 0; iteration < 20000; iteration++ {
		key := Integer(-int64(random.IntN(500)))
		value := Integer(int64(iteration))
		if random.IntN(3) == 0 {
			value = Nil()
			delete(expected, key)
		} else {
			expected[key] = value
		}
		table.set(key, value)
		if int(table.entries.live) != len(expected) {
			test.Fatal("entry count differs")
		}
		for range 4 {
			key := Integer(-int64(random.IntN(500)))
			if actual := table.get(key); actual != expected[key] {
				test.Fatalf("lookup differs for %v: %v != %v", key, actual, expected[key])
			}
		}
	}
}

func TestNextWithDeletedCurrentKey(test *testing.T) {
	state := newTestState(test)
	table := newTestTable(test, state, 0)
	for index := int64(1); index <= 200; index++ {
		requireSet(test, state, table, Integer(index), Integer(index))
		requireSet(test, state, table, Integer(-index), Integer(index))
	}
	seen := make(map[Value]bool)
	key := Nil()
	for {
		next, value, ok, err := state.Next(table, key)
		if err != nil {
			test.Fatal(err)
		}
		if !ok {
			break
		}
		if seen[next] || value.Kind() == NilKind {
			test.Fatal("duplicate or empty entry")
		}
		seen[next] = true
		requireSet(test, state, table, next, Nil())
		key = next
	}
	if len(seen) != 400 {
		test.Fatalf("visited %d entries", len(seen))
	}
	if _, _, _, err := state.Next(table, Integer(-1000)); !errors.Is(err, ErrInvalidIterationKey) {
		test.Fatalf("invalid continuation accepted: %v", err)
	}
	if _, _, ok, err := state.Next(table, Nil()); ok || err != nil {
		test.Fatal("deleted table is not empty")
	}
}

func TestDeletedHashKeysAreNotRoots(test *testing.T) {
	state := newTestState(test)
	table := newTestTable(test, state, 0)
	retainTestValue(test, state, table)
	key := newTestTable(test, state, 0)
	requireSet(test, state, table, key, Integer(7))
	requireSet(test, state, table, key, Nil())
	collectTestState(test, state)
	if err := state.validate(key); !errors.Is(err, ErrInvalidValue) {
		test.Fatal("tombstone rooted key")
	}
}
