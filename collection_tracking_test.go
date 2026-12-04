package lua

import "testing"

func TestTrackedTableChangesAndFinalizerRegistration(test *testing.T) {
	state := newTestState(test)
	table := newTestTable(test, state, 0)
	root := retainTestValue(test, state, table)
	for range 3 {
		if err := state.SetWeakness(table, true, true); err != nil {
			test.Fatal(err)
		}
		if err := state.SetWeakness(table, false, false); err != nil {
			test.Fatal(err)
		}
	}
	collectTestState(test, state)
	if len(state.collection.weakTables) != 0 {
		test.Fatal("disabled weak table remained tracked")
	}
	if err := state.SetWeakness(table, true, false); err != nil {
		test.Fatal(err)
	}
	if len(state.collection.weakTables) != 1 {
		test.Fatal("weak table was not tracked again")
	}
	calls := 0
	second := func(_ *State, _ Value) error { calls++; return nil }
	if err := state.SetFinalizer(table, func(state *State, value Value) error {
		calls++
		return state.SetFinalizer(value, second)
	}); err != nil {
		test.Fatal(err)
	}
	root.Close()
	collectTestState(test, state)
	collectTestState(test, state)
	collectTestState(test, state)
	if calls != 2 {
		test.Fatalf("finalizer calls: %d", calls)
	}
	collectTestState(test, state)
	if len(state.collection.weakTables) != 0 || len(state.collection.finalizerTables) != 0 {
		test.Fatal("dead table remained tracked")
	}
}
