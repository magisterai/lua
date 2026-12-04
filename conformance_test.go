package lua

import (
	"testing"

	"magisterai/lua/internal/conformance"
)

// conformanceSources are chunks about the language and the runtime's own libraries. the chunks
// about the string, table, math and utf8 libraries are with those libraries.
var conformanceSources = map[string][]string{}

var conformanceSuite = conformance.Suite{
	Golden: "testdata/conformance.json", Sources: conformanceSources, Run: conformanceResult,
}

func conformanceResult(test *testing.T, source string) string {
	test.Helper()
	state := newTestState(test)
	// room for a chunk that recurses until the stack overflows, more than once.
	if err := state.SetLimits(50_000_000, 200_000); err != nil {
		test.Fatal(err)
	}
	program, err := Compile(conformance.ChunkName, source)
	if err != nil {
		return conformance.Failure
	}
	environment := newTestTable(test, state, 0)
	openLibraries(test, state, environment)
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		test.Fatal(err)
	}
	function, err := loaded.Function(0)
	if err != nil {
		test.Fatal(err)
	}
	values, err := state.Call(function, nil, nil)
	if err != nil {
		return conformance.Failure
	}
	for _, value := range values {
		if value.Kind() > StringKind {
			test.Fatalf("conformance chunks must return scalars: %s", source)
		}
	}
	return encodeResults(state, values)
}

func TestConformance(test *testing.T)     { conformanceSuite.Check(test) }
func TestReferenceGolden(test *testing.T) { conformanceSuite.CheckReference(test) }
