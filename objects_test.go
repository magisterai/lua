package lua

import "testing"

func testObjectValues(test *testing.T, state *State) map[Kind]Value {
	test.Helper()
	text, err := state.String("object boundary")
	if err != nil {
		test.Fatal(err)
	}
	function, err := state.NewHostFunction(func(CallContext) (int, error) { return 0, nil })
	if err != nil {
		test.Fatal(err)
	}
	return map[Kind]Value{StringKind: text, TableKind: newTestTable(test, state, 0), FunctionKind: function}
}

func TestCheckedObjectBoundaries(test *testing.T) {
	state, other := newTestState(test), newTestState(test)
	stale := testObjectValues(test, state)
	collectTestState(test, state)
	live, foreign := testObjectValues(test, state), testObjectValues(test, other)
	accessors := []struct {
		name     string
		kind     Kind
		expected error
		access   func(Value) error
	}{
		{"text", StringKind, ErrStringExpected, func(value Value) error { _, err := state.Text(value); return err }},
		{"get", TableKind, ErrTableExpected, func(value Value) error {
			_, err := state.Get(value, Integer(1))
			return err
		}},
		{"set", TableKind, ErrTableExpected, func(value Value) error { return state.Set(value, Integer(1), Nil()) }},
		{"length", TableKind, ErrTableExpected, func(value Value) error {
			_, err := state.TableLength(value)
			return err
		}},
		{"weakness", TableKind, ErrTableExpected, func(value Value) error {
			return state.SetWeakness(value, false, false)
		}},
		{"finalizer", TableKind, ErrTableExpected, func(value Value) error { return state.SetFinalizer(value, nil) }},
		{"call", FunctionKind, ErrFunctionExpected, func(value Value) error {
			_, err := state.Call(value, nil, nil)
			return err
		}},
	}
	for _, accessor := range accessors {
		test.Run(accessor.name, func(test *testing.T) {
			if err := accessor.access(live[accessor.kind]); err != nil {
				test.Fatal(err)
			}
			for _, scalar := range []Value{Nil(), Integer(7), Boolean(false)} {
				if err := accessor.access(scalar); err != accessor.expected {
					test.Fatalf("scalar error: %v, want %v", err, accessor.expected)
				}
			}
			for _, kind := range []Kind{StringKind, TableKind, FunctionKind} {
				if kind != accessor.kind {
					if err := accessor.access(live[kind]); err != accessor.expected {
						test.Fatalf("wrong type error: %v, want %v", err, accessor.expected)
					}
				}
				for _, invalid := range []Value{stale[kind], foreign[kind]} {
					if err := accessor.access(invalid); err != ErrInvalidValue {
						test.Fatalf("invalid handle error: %v", err)
					}
				}
			}
		})
	}
	if _, err := state.Close(); err != nil {
		test.Fatal(err)
	}
	for _, accessor := range accessors {
		for _, value := range []Value{Nil(), live[accessor.kind], foreign[accessor.kind], stale[accessor.kind]} {
			if err := accessor.access(value); err != ErrClosedState {
				test.Fatalf("%s on closed state: %v", accessor.name, err)
			}
		}
	}
}

func TestObjectKeysArgumentsAndValuesRemainChecked(test *testing.T) {
	state, other := newTestState(test), newTestState(test)
	stale := testObjectValues(test, state)
	collectTestState(test, state)
	foreign := testObjectValues(test, other)
	table := newTestTable(test, state, 1)
	requireSet(test, state, table, Integer(1), Integer(19))
	called := false
	function, err := state.NewHostFunction(func(CallContext) (int, error) { called = true; return 0, nil })
	if err != nil {
		test.Fatal(err)
	}
	for _, values := range []map[Kind]Value{stale, foreign} {
		for _, value := range values {
			if _, err := state.Get(table, value); err != ErrInvalidValue {
				test.Fatalf("invalid key read: %v", err)
			}
			if err := state.Set(table, value, Integer(1)); err != ErrInvalidValue {
				test.Fatalf("invalid key write: %v", err)
			}
			if err := state.Set(table, Integer(1), value); err != ErrInvalidValue {
				test.Fatalf("invalid stored value: %v", err)
			}
			requireGet(test, state, table, Integer(1), Integer(19))
			if _, err := state.Call(function, []Value{value}, nil); err != ErrInvalidValue || called {
				test.Fatalf("invalid call argument reached callback: %v", err)
			}
		}
	}
	if _, err := state.Call(Nil(), []Value{foreign[TableKind]}, nil); err != ErrFunctionExpected {
		test.Fatalf("function must be checked before arguments: %v", err)
	}
}

func TestResolvedFunctionSurvivesCallbackAllocationAndCollection(test *testing.T) {
	state := newTestState(test)
	function, err := state.NewHostFunction(func(call CallContext) (int, error) {
		for range 1024 {
			if _, err := state.NewHostFunction(func(CallContext) (int, error) { return 0, nil }); err != nil {
				return 0, err
			}
		}
		collectTestState(test, state)
		return 1, call.SetResult(0, Integer(37))
	})
	if err != nil {
		test.Fatal(err)
	}
	for range 2 {
		values, err := state.Call(function, nil, nil)
		requireResults(test, values, []Value{Integer(37)}, err)
	}
}

func FuzzCheckedObjectHandles(fuzz *testing.F) {
	fuzz.Add(uint8(0), uint64(0), uint32(0), uint32(1))
	fuzz.Add(uint8(1), uint64(1), uint32(0), uint32(1))
	fuzz.Add(uint8(2), uint64(0), ^uint32(0), ^uint32(0))
	fuzz.Fuzz(func(test *testing.T, tag uint8, ownerOffset uint64, index, generation uint32) {
		state := newTestState(test)
		live := testObjectValues(test, state)
		kind := StringKind + Kind(tag%3)
		value := objectValue(kind, state.owner+ownerOffset, index, generation)
		valid := value.Equal(live[kind])
		_, textError := state.Text(value)
		_, tableError := state.Get(value, Integer(1))
		_, functionError := state.Call(value, nil, nil)
		for _, result := range []struct {
			kind      Kind
			actual    error
			typeError error
		}{
			{StringKind, textError, ErrStringExpected},
			{TableKind, tableError, ErrTableExpected},
			{FunctionKind, functionError, ErrFunctionExpected},
		} {
			expected := ErrInvalidValue
			if valid {
				expected = result.typeError
				if kind == result.kind {
					expected = nil
				}
			}
			if result.actual != expected {
				test.Fatalf("kind %d: error %v, want %v", result.kind, result.actual, expected)
			}
		}
	})
}
