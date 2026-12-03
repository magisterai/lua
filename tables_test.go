package lua

import (
	"errors"
	"math"
	"testing"
)

func newTestState(test testing.TB) *State {
	test.Helper()
	state := NewState()
	test.Cleanup(func() {
		if _, err := state.Close(); err != nil {
			test.Error(err)
		}
	})
	return state
}

func newTestTable(test testing.TB, state *State, capacity int) Value {
	test.Helper()
	value, err := state.NewTable(capacity)
	if err != nil {
		test.Fatal(err)
	}
	return value
}

func retainTestValue(test testing.TB, state *State, value Value) *Reference {
	test.Helper()
	reference, err := state.Retain(value)
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(reference.Close)
	return reference
}

func requireSet(test testing.TB, state *State, table, key, value Value) {
	test.Helper()
	if err := state.Set(table, key, value); err != nil {
		test.Fatal(err)
	}
}

func requireGet(test testing.TB, state *State, table, key, expected Value) {
	test.Helper()
	actual, err := state.Get(table, key)
	if err != nil || !actual.Equal(expected) {
		test.Fatalf("table lookup = %+v, %v; want %+v", actual, err, expected)
	}
}

func TestTableKeysAndArrayMigration(test *testing.T) {
	state := newTestState(test)
	table := newTestTable(test, state, 0)
	requireSet(test, state, table, Integer(3), Integer(30))
	requireSet(test, state, table, Float(1), Integer(10))
	requireSet(test, state, table, Integer(2), Integer(20))
	requireGet(test, state, table, Float(3), Integer(30))
	requireSet(test, state, table, Float(math.Copysign(0, -1)), Integer(7))
	requireGet(test, state, table, Integer(0), Integer(7))
	requireSet(test, state, table, Integer(1<<53+1), Integer(99))
	requireGet(test, state, table, Float(1<<53), Nil())
	key, err := state.String("field\x00with\xffbytes")
	if err != nil {
		test.Fatal(err)
	}
	same, _ := state.String("field\x00with\xffbytes")
	requireSet(test, state, table, key, Boolean(true))
	requireGet(test, state, table, same, Boolean(true))
	requireSet(test, state, table, same, Nil())
	requireGet(test, state, table, key, Nil())
	for _, key := range []Value{Nil(), Float(math.NaN())} {
		if err := state.Set(table, key, Integer(1)); !errors.Is(err, ErrInvalidKey) {
			test.Fatal("invalid assignment key accepted")
		}
		requireGet(test, state, table, key, Nil())
	}
	length, err := state.TableLength(table)
	if err != nil || length != 3 {
		test.Fatalf("length = %d, %v", length, err)
	}
	requireSet(test, state, table, Integer(3), Nil())
	length, _ = state.TableLength(table)
	if length != 2 {
		test.Fatal("length did not shrink after deletion")
	}
	for index := int64(3); index <= 32; index++ {
		requireSet(test, state, table, Integer(index), Integer(index))
	}
	object := &state.tables.find(table).value
	if len(object.array) < 32 {
		test.Fatal("storage growth did not migrate dense integer keys")
	}
}

func TestObjectOwnershipAndGeneration(test *testing.T) {
	state, other := newTestState(test), newTestState(test)
	value := newTestTable(test, state, 0)
	foreign := newTestTable(test, other, 0)
	if value.Equal(foreign) {
		test.Fatal("distinct states share object identities")
	}
	if err := state.Set(value, Integer(1), foreign); err != ErrInvalidValue {
		test.Fatal("foreign value accepted")
	}
	root := retainTestValue(test, state, value)
	if _, err := state.Collect(); err != nil {
		test.Fatal(err)
	}
	if _, err := root.Value(); err != nil {
		test.Fatal(err)
	}
	root.Close()
	if _, err := state.Collect(); err != nil {
		test.Fatal(err)
	}
	replacement := newTestTable(test, state, 0)
	if replacement.index() != value.index() || replacement.Equal(value) {
		test.Fatal("slot reuse must advance the generation")
	}
	if _, err := state.Retain(value); err != ErrInvalidValue {
		test.Fatal("stale handle accepted")
	}
	if _, err := root.Value(); err != ErrReleasedRoot {
		test.Fatal("released root remains accessible")
	}
	state.tables.find(replacement).generation = math.MaxUint32
	if _, err := state.Collect(); err != nil {
		test.Fatal(err)
	}
	if next := newTestTable(test, state, 0); next.index() == replacement.index() {
		test.Fatal("exhausted generation was reused")
	}
}

func FuzzTableNumericKeys(fuzz *testing.F) {
	fuzz.Add(int64(1), uint64(0x3ff0000000000000))
	fuzz.Add(int64(1<<53+1), math.Float64bits(1<<53))
	fuzz.Fuzz(func(test *testing.T, integer int64, bits uint64) {
		state := newTestState(test)
		table := newTestTable(test, state, 0)
		requireSet(test, state, table, Integer(integer), Boolean(true))
		key := Float(math.Float64frombits(bits))
		actual, err := state.Get(table, key)
		if err != nil || actual.Truth() != Integer(integer).Equal(key) {
			test.Fatal("numeric key equality differs from value equality")
		}
	})
}
