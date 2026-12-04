package lua

import (
	"encoding/json"
	"os"
	"sort"
	"testing"
)

const conformanceGolden = "testdata/conformance.json"

// conformanceSources are chunks whose results C Lua 5.5 decides. the golden file records what the
// reference interpreter returned for each, so the ordinary suite needs no interpreter; the
// reference test checks the file against a real one and rewrites it when asked to.
var conformanceSources = map[string][]string{}

func conformanceResult(test *testing.T, source string) string {
	test.Helper()
	state := newTestState(test)
	// room for a chunk that recurses until the stack overflows, more than once.
	if err := state.SetLimits(50_000_000, 200_000); err != nil {
		test.Fatal(err)
	}
	program, err := Compile("conformance.lua", source)
	if err != nil {
		return "error\n"
	}
	environment := newTestTable(test, state, 0)
	if err := state.OpenBase(environment); err != nil {
		test.Fatal(err)
	}
	if err := state.OpenString(environment); err != nil {
		test.Fatal(err)
	}
	if err := state.OpenMath(environment); err != nil {
		test.Fatal(err)
	}
	if err := state.OpenTable(environment); err != nil {
		test.Fatal(err)
	}
	if err := state.OpenUTF8(environment); err != nil {
		test.Fatal(err)
	}
	if err := state.OpenCoroutine(environment); err != nil {
		test.Fatal(err)
	}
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
		return "error\n"
	}
	for _, value := range values {
		if value.Kind() > StringKind {
			test.Fatalf("conformance chunks must return scalars: %s", source)
		}
	}
	return encodeResults(state, values)
}

func readConformanceGolden(test *testing.T) map[string]string {
	test.Helper()
	golden := map[string]string{}
	if content, err := os.ReadFile(conformanceGolden); err == nil {
		if err := json.Unmarshal(content, &golden); err != nil {
			test.Fatal(err)
		}
	}
	return golden
}

func TestConformance(test *testing.T) {
	golden := readConformanceGolden(test)
	for area, sources := range conformanceSources {
		for _, source := range sources {
			test.Run(area, func(test *testing.T) {
				expected, recorded := golden[source]
				if !recorded {
					test.Fatalf("no reference result recorded; run the reference test with "+
						"LUA_UPDATE_GOLDEN=1:\n%s", source)
				}
				if actual := conformanceResult(test, source); actual != expected {
					test.Fatalf("%s\nGo:    %q\nC Lua: %q", source, actual, expected)
				}
			})
		}
	}
}

func TestReferenceGolden(test *testing.T) {
	executable := referenceExecutable(test)
	golden, update := readConformanceGolden(test), os.Getenv("LUA_UPDATE_GOLDEN") != ""
	current := map[string]string{}
	for _, sources := range conformanceSources {
		for _, source := range sources {
			if expected, recorded := golden[source]; recorded && !update {
				requireReferenceOutput(test, executable, source, expected)
			}
			if update {
				current[source] = referenceOutput(test, executable, source)
			}
		}
	}
	if !update {
		return
	}
	keys := make([]string, 0, len(current))
	for key := range current {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	content, err := json.MarshalIndent(current, "", "\t")
	if err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(conformanceGolden, append(content, '\n'), 0o644); err != nil {
		test.Fatal(err)
	}
}
