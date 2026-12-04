package lua

import "testing"

// a write through a remembered slot must leave the table's bookkeeping as an ordinary write
// would: the count of live entries decides when the hash part is rebuilt and how large.
func TestHintedWritesKeepTableCounts(test *testing.T) {
	state := newTestState(test)
	table := newTestTable(test, state, 0)
	retainTestValue(test, state, table)
	function := compileControlSource(test, state, `local t = ...
		local function set(value) t.x = value end
		local function other(value) t.y = value end
		set(1); set(2); set(nil); set(nil); set(3); other(1); set(nil); other(nil); other(2); set(4); set(5)
		for round = 1, 20 do set(round); if round % 3 == 0 then set(nil) end; other(round % 2 == 0 and round or nil) end
		return t.x, t.y`, nil)
	values, err := state.Call(function, []Value{table}, nil)
	requireResults(test, values, []Value{Integer(20), Integer(20)}, err)
	object := &state.tables.at(table.index()).value
	live := 0
	for _, entry := range object.entries.slots {
		if entry.key.Kind() != NilKind && entry.value.Kind() != NilKind {
			live++
		}
	}
	if live != 2 || int(object.entries.live) != live {
		test.Fatalf("the table counts %d live entries and holds %d", object.entries.live, live)
	}
}
