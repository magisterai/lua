package lua_test

import (
	"strings"
	"testing"

	"github.com/magisterai/lua"
)

func dumped(test *testing.T, state *lua.State, source string, strip bool) []byte {
	test.Helper()
	program, err := lua.Compile("dumped.lua", source)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.Load(program)
	if err != nil {
		test.Fatal(err)
	}
	defer loaded.Close()
	function, _ := loaded.Function(0)
	chunk, err := state.Dump(function, strip)
	if err != nil {
		test.Fatal(err)
	}
	return chunk
}

// a chunk dumped in one state loads in another of the same process, and runs as the source would.
func TestDumpedChunksLoadInAnotherState(test *testing.T) {
	first := lua.NewState()
	defer first.Close()
	chunk := dumped(test, first, `local function twice(x) return x * 2 end; return twice(...) + 1, "done"`, false)
	program, err := lua.Undump(chunk)
	if err != nil {
		test.Fatal(err)
	}
	second := lua.NewState()
	defer second.Close()
	loaded, err := second.Load(program)
	if err != nil {
		test.Fatal(err)
	}
	defer loaded.Close()
	function, _ := loaded.Function(0)
	results, err := second.Call(function, []lua.Value{lua.Integer(20)}, nil)
	if err != nil {
		test.Fatal(err)
	}
	if text, _ := second.Text(results[1]); results[0] != lua.Integer(41) || text != "done" {
		test.Fatalf("a dumped chunk returned %v and %q", results[0], text)
	}
}

// only bytes this process dumped are a chunk: one changed byte anywhere, a missing byte or an
// added one, and the chunk is refused before anything in it is read.
func TestOnlyDumpedChunksAreLoaded(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	chunk := dumped(test, state, `return 1 + 1`, true)
	if _, err := lua.Undump(chunk); err != nil {
		test.Fatal(err)
	}
	for position := range chunk {
		altered := append([]byte(nil), chunk...)
		altered[position] ^= 1
		if _, err := lua.Undump(altered); err == nil {
			test.Fatalf("a chunk with byte %d changed was loaded", position)
		}
	}
	for _, other := range [][]byte{nil, chunk[:len(chunk)-1], append(append([]byte(nil), chunk...), 0), []byte("\x1bLua"),
		[]byte("return 1")} {
		if _, err := lua.Undump(other); err == nil || !strings.Contains(err.Error(), "bad binary format") {
			test.Fatalf("%q: error %v", other, err)
		}
	}
}

func TestOnlyLuaFunctionsAreDumped(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	host, err := state.NewHostFunction(func(lua.CallContext) (int, error) { return 0, nil })
	if err != nil {
		test.Fatal(err)
	}
	if _, err := state.Dump(host, false); err == nil {
		test.Fatal("a host function was dumped")
	}
	if _, err := state.Dump(lua.Integer(1), false); err == nil {
		test.Fatal("a number was dumped")
	}
	other := lua.NewState()
	defer other.Close()
	foreign, _ := other.NewTable(0)
	if _, err := state.Dump(foreign, false); err == nil {
		test.Fatal("a value of another state was dumped")
	}
}
