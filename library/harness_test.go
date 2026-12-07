package library

import (
	"io"
	"runtime"
	"strings"
	"testing"

	"github.com/magisterai/lua"
	"github.com/magisterai/lua/internal/conformance"
)

func newState(test testing.TB) *lua.State {
	test.Helper()
	state := lua.NewState()
	test.Cleanup(func() {
		if _, err := state.Close(); err != nil {
			test.Error(err)
		}
	})
	return state
}

// limitedState is a state with a memory limit and room for long loops.
func limitedState(test testing.TB, limit uint64) *lua.State {
	test.Helper()
	state := newState(test)
	if err := state.SetLimits(1<<40, 10_000); err != nil {
		test.Fatal(err)
	}
	if err := state.SetMemoryLimit(limit); err != nil {
		test.Fatal(err)
	}
	return state
}

func collect(test testing.TB, state *lua.State) {
	test.Helper()
	if _, err := state.Collect(); err != nil {
		test.Fatal(err)
	}
}

// everything is the libraries of the runtime and of this package, the way a host that withholds
// nothing lists them. the chunks of these tests reach the machine's files and clock, but not its
// terminal, and cannot end the test.
var everything = []lua.Library{
	lua.Base, lua.Coroutine, lua.Debug, lua.Package(nil), String, Math, Table, UTF8, IO(quietFiles()), OS(stayingSystem()),
}

func quietFiles() Files {
	files := LocalFiles()
	files.Input, files.Output, files.Error = strings.NewReader(""), io.Discard, io.Discard
	return files
}

func stayingSystem() System {
	system := LocalSystem()
	system.Exit = nil
	return system
}

// compiled is a chunk loaded into a fresh environment that has every library.
func compiled(test testing.TB, state *lua.State, name, source string) (lua.Value, error) {
	test.Helper()
	program, err := lua.Compile(name, source)
	if err != nil {
		return lua.Nil(), err
	}
	environment, err := state.NewEnvironment(everything...)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(loaded.Close)
	function, err := loaded.Function(0)
	if err != nil {
		test.Fatal(err)
	}
	return function, nil
}

// chunk is compiled for a source that must compile.
func chunk(test testing.TB, state *lua.State, source string) lua.Value {
	test.Helper()
	function, err := compiled(test, state, "library.lua", source)
	if err != nil {
		test.Fatal(err)
	}
	return function
}

// conformanceSources are chunks about the string, table, math and utf8 libraries.
var conformanceSources = map[string][]string{}

var conformanceSuite = conformance.Suite{
	Golden: "testdata/conformance.json", Sources: conformanceSources, Run: conformanceResult, Skip: forAUnixShell,
}

// forAUnixShell is the reason a chunk is not run on Windows: the commands it gives the shell are
// a Unix shell's, and so are the results recorded for it.
func forAUnixShell(source string) string {
	if runtime.GOOS == "windows" && (strings.Contains(source, "io.popen(") || strings.Contains(source, `os.execute("`)) {
		return "the chunk runs commands of a Unix shell"
	}
	return ""
}

func conformanceResult(test *testing.T, source string) string {
	test.Helper()
	state := newState(test)
	if err := state.SetLimits(50_000_000, 200_000); err != nil {
		test.Fatal(err)
	}
	function, err := compiled(test, state, conformance.ChunkName, source)
	if err != nil {
		return conformance.Failure
	}
	values, err := state.Call(function, nil, nil)
	if err != nil {
		return conformance.Failure
	}
	var results conformance.Results
	for _, value := range values {
		switch value.Kind() {
		case lua.NilKind:
			results.Nil()
		case lua.BooleanKind:
			results.Boolean(value.Truth())
		case lua.IntegerKind:
			integer, _ := value.Integer()
			results.Integer(integer)
		case lua.FloatKind:
			number, _ := value.Float()
			results.Float(number)
		case lua.StringKind:
			text, _ := state.Text(value)
			results.String(text)
		default:
			test.Fatalf("conformance chunks must return scalars: %s", source)
		}
	}
	return results.Text()
}

func TestConformance(test *testing.T)     { conformanceSuite.Check(test) }
func TestReferenceGolden(test *testing.T) { conformanceSuite.CheckReference(test) }
