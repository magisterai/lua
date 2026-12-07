// Package conformance compares what chunks return with what C Lua 5.5 returned for them. It
// knows nothing of the runtime: a test package says how a chunk is run, and this package keeps
// the recorded results, checks them, and asks a real interpreter when one is named.
package conformance

import (
	"encoding/json"
	"os"
	"sort"
	"testing"
)

// Suite is a set of chunks whose results the reference decides. The golden file records what the
// reference returned for each, so an ordinary test run needs no interpreter.
type Suite struct {
	// Golden is the path of the file of recorded results.
	Golden string
	// Sources are the chunks, by the area of the language or library they are about.
	Sources map[string][]string
	// Run returns a chunk's results as a Results wrote them, or Failure.
	Run func(test *testing.T, source string) string
	// Skip, when it is set, gives the reason a chunk is not run on this machine, or nothing.
	Skip func(source string) string
}

func (suite *Suite) recorded(test *testing.T) map[string]string {
	test.Helper()
	golden := map[string]string{}
	if content, err := os.ReadFile(suite.Golden); err == nil {
		if err := json.Unmarshal(content, &golden); err != nil {
			test.Fatal(err)
		}
	}
	return golden
}

// Check runs every chunk and compares its results with the recorded ones.
func (suite *Suite) Check(test *testing.T) {
	golden := suite.recorded(test)
	for area, sources := range suite.Sources {
		for _, source := range sources {
			test.Run(area, func(test *testing.T) {
				if suite.Skip != nil {
					if reason := suite.Skip(source); reason != "" {
						test.Skip(reason)
					}
				}
				expected, recorded := golden[source]
				if !recorded {
					test.Fatalf("no reference result recorded; run the reference test with "+
						"LUA_UPDATE_GOLDEN=1:\n%s", source)
				}
				if actual := suite.Run(test, source); actual != expected {
					test.Fatalf("%s\nGo:    %q\nC Lua: %q", source, actual, expected)
				}
			})
		}
	}
}

// CheckReference compares the recorded results with a real interpreter, the one LUA_REFERENCE
// names, and skips the test when none is named. With LUA_UPDATE_GOLDEN set it writes the file
// anew from what the interpreter returns.
func (suite *Suite) CheckReference(test *testing.T) {
	executable := ReferenceExecutable(test)
	golden, update := suite.recorded(test), os.Getenv("LUA_UPDATE_GOLDEN") != ""
	current := map[string]string{}
	for _, sources := range suite.Sources {
		for _, source := range sources {
			if expected, recorded := golden[source]; recorded && !update {
				RequireReferenceOutput(test, executable, source, expected)
			}
			if update {
				current[source] = ReferenceOutput(test, executable, source)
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
	if err := os.WriteFile(suite.Golden, append(content, '\n'), 0o644); err != nil {
		test.Fatal(err)
	}
}
