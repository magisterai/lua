package lua

import (
	"errors"
	"reflect"
	"testing"
)

func collectTestState(test testing.TB, state *State) CollectionStats {
	test.Helper()
	stats, err := state.Collect()
	if err != nil {
		test.Fatal(err)
	}
	return stats
}

func TestEphemeronCyclesAndConvergence(test *testing.T) {
	state := newTestState(test)
	weak := newTestTable(test, state, 0)
	retainTestValue(test, state, weak)
	if err := state.SetWeakness(weak, true, false); err != nil {
		test.Fatal(err)
	}
	key, value := newTestTable(test, state, 0), newTestTable(test, state, 1)
	requireSet(test, state, weak, key, value)
	requireSet(test, state, value, Integer(1), key)
	collectTestState(test, state)
	if state.Objects().Tables != 1 {
		test.Fatal("an ephemeron value kept its own dead key alive")
	}
	first, second, third := newTestTable(test, state, 0), newTestTable(test, state, 0), newTestTable(test, state, 0)
	root := retainTestValue(test, state, first)
	requireSet(test, state, weak, first, second)
	requireSet(test, state, weak, second, third)
	collectTestState(test, state)
	requireGet(test, state, weak, second, third)
	root.Close()
	collectTestState(test, state)
	if state.Objects().Tables != 1 {
		test.Fatal("ephemeron chain survived without a live root")
	}
}

func TestWeakValuesAndStrings(test *testing.T) {
	for _, weakKeys := range []bool{false, true} {
		state := newTestState(test)
		weak := newTestTable(test, state, 1)
		retainTestValue(test, state, weak)
		if err := state.SetWeakness(weak, weakKeys, true); err != nil {
			test.Fatal(err)
		}
		dead := newTestTable(test, state, 0)
		text, _ := state.String("strings survive weak edges")
		requireSet(test, state, weak, Integer(1), dead)
		requireSet(test, state, weak, Integer(2), text)
		collectTestState(test, state)
		requireGet(test, state, weak, Integer(1), Nil())
		requireGet(test, state, weak, Integer(2), text)
		if state.Objects().Strings != 1 || state.Objects().Tables != 1 {
			test.Fatal("weak table collected the wrong objects")
		}
	}
}

func TestFinalizerOrderResurrectionAndWeakEdges(test *testing.T) {
	state := newTestState(test)
	weakValues, weakKeys := newTestTable(test, state, 0), newTestTable(test, state, 0)
	retainTestValue(test, state, weakValues)
	retainTestValue(test, state, weakKeys)
	if err := state.SetWeakness(weakValues, false, true); err != nil {
		test.Fatal(err)
	}
	if err := state.SetWeakness(weakKeys, true, false); err != nil {
		test.Fatal(err)
	}
	var order []int
	var resurrected *Reference
	for position := 0; position < 3; position++ {
		value := newTestTable(test, state, 0)
		requireSet(test, state, weakValues, Integer(int64(position)), value)
		requireSet(test, state, weakKeys, value, Integer(int64(position)))
		err := state.SetFinalizer(value, func(state *State, value Value) error {
			order = append(order, position)
			requireGet(test, state, weakValues, Integer(int64(position)), Nil())
			requireGet(test, state, weakKeys, value, Integer(int64(position)))
			if _, err := state.Collect(); err != ErrCollectionActive {
				test.Fatal("recursive collection allowed")
			}
			if position == 1 {
				var err error
				resurrected, err = state.Retain(value)
				return err
			}
			return nil
		})
		if err != nil {
			test.Fatal(err)
		}
	}
	stats := collectTestState(test, state)
	if stats.Finalized != 3 || !reflect.DeepEqual(order, []int{2, 1, 0}) {
		test.Fatalf("finalization order = %v", order)
	}
	collectTestState(test, state)
	if state.Objects().Tables != 3 {
		test.Fatal("resurrection did not preserve exactly one finalized object")
	}
	resurrected.Close()
	collectTestState(test, state)
	if state.Objects().Tables != 2 || len(order) != 3 {
		test.Fatal("finalized objects were retained or finalized twice")
	}
}

func TestFinalizerAllocationAndShutdown(test *testing.T) {
	state := newTestState(test)
	value := newTestTable(test, state, 0)
	warning := errors.New("finalizer warning")
	invocations := 0
	if err := state.SetFinalizer(value, func(state *State, value Value) error {
		invocations++
		for range 128 {
			newTestTable(test, state, 0)
		}
		return warning
	}); err != nil {
		test.Fatal(err)
	}
	stats, err := state.Close()
	if err != nil || invocations != 1 || len(stats.Warnings) != 1 || stats.Warnings[0] != warning {
		test.Fatalf("shutdown finalizer result: %+v, %v", stats, err)
	}
	if state.Objects() != (ObjectCounts{}) {
		test.Fatal("closed state retained objects")
	}
	if _, err := state.String("closed"); err != ErrClosedState {
		test.Fatal("closed state accepted an allocation")
	}
}

func TestReleasedObjectsDoNotRetainStrings(test *testing.T) {
	state := newTestState(test)
	text, _ := state.String("temporary")
	if stats := collectTestState(test, state); stats.Released != 1 {
		test.Fatal("unrooted string was retained by the intern table")
	}
	if _, err := state.Text(text); err != ErrInvalidValue {
		test.Fatal("collected string is still accessible")
	}
	if len(state.interned) != 0 {
		test.Fatal("intern table retains dead text")
	}
}

func TestFinalizerReachesUnrootedWeakTable(test *testing.T) {
	state := newTestState(test)
	finalized := newTestTable(test, state, 1)
	weak := newTestTable(test, state, 1)
	dead := newTestTable(test, state, 0)
	if err := state.SetWeakness(weak, false, true); err != nil {
		test.Fatal(err)
	}
	requireSet(test, state, finalized, Integer(1), weak)
	requireSet(test, state, weak, Integer(1), dead)
	if err := state.SetFinalizer(finalized, func(state *State, value Value) error {
		requireGet(test, state, value, Integer(1), weak)
		requireGet(test, state, weak, Integer(1), Nil())
		return nil
	}); err != nil {
		test.Fatal(err)
	}
	stats := collectTestState(test, state)
	if stats.Finalized != 1 || state.Objects().Tables != 2 {
		test.Fatalf("unexpected finalizer reachability: %+v, %+v", stats, state.Objects())
	}
	collectTestState(test, state)
	if state.Objects().Tables != 0 {
		test.Fatal("finalization graph remained live")
	}
}
