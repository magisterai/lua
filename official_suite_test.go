package lua

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

const (
	officialSuiteDirectory = "refrences/lua-c/testes"
	officialSuiteBaseline  = "testdata/official-suite.json"
)

// officialOutcome is how far one file of C Lua's own test suite gets. the files print as they
// go, a line for each group of tests, so the count of lines printed measures progress; position
// and reason say what stopped a file that did not finish.
type officialOutcome struct {
	Passed   bool   `json:"passed"`
	Printed  int    `json:"printed"`
	Position string `json:"position,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

type lineCounter struct{ lines int }

// with LUA_SUITE_OUTPUT set, what the files print is shown, for working out why one stops.
func (counter *lineCounter) Write(content []byte) (int, error) {
	if os.Getenv("LUA_SUITE_OUTPUT") != "" {
		os.Stderr.Write(content)
	}
	counter.lines += strings.Count(string(content), "\n")
	return len(content), nil
}

var officialPosition = regexp.MustCompile(`^([^:]+:\d+):(?:\d+:)? `)

// the files that are not tests of the language: the driver, tests of the standalone
// interpreter and of the C API, and ones that need gigabytes.
var officialSuiteExcluded = map[string]string{
	"all.lua": "the driver", "main.lua": "tests the standalone interpreter", "api.lua": "tests the C API",
	"heavy.lua": "needs gigabytes", "verybig.lua": "needs gigabytes", "tracegc.lua": "a module for the driver",
	"bwcoercion.lua": "a module other files load", "memerr.lua": "tests the C allocator",
}

// officialSuiteStruck are assertions the runner strikes from a file before it runs it. each one
// tests that two equal strings are two objects, which only the %p format can tell and which is
// not so here, where every string is interned. struck, they let the rest of the file run.
var officialSuiteStruck = map[string][]string{
	"literals.lua": {`assert(sd == s1 and getadd(sd) ~= a1)`},
	"pm.lua":       {`assert(r == s and string.format("%p", s) ~= string.format("%p", r))`},
	"strings.lua":  {`assert(topointer(s1) ~= topointer(s2))`},
}

func officialSuitePath(test *testing.T) string {
	directory := officialSuiteDirectory
	if chosen := os.Getenv("LUA_TESTS"); chosen != "" {
		directory = chosen
	}
	if _, err := os.Stat(filepath.Join(directory, "all.lua")); err != nil {
		test.Skipf("C Lua's test suite is not at %s; set LUA_TESTS", directory)
	}
	return directory
}

// officialModule compiles one file of the suite as a function of the given environment.
func officialModule(test *testing.T, state *State, environment Value, path string) (Value, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return Nil(), err
	}
	source := string(content)
	for _, assertion := range officialSuiteStruck[filepath.Base(path)] {
		if strings.Count(source, assertion) != 1 {
			test.Fatalf("%s no longer has the one assertion that is struck from it: %s", path, assertion)
		}
		// the line stays, as a comment, so that every other line keeps its number.
		source = strings.Replace(source, assertion, "-- "+assertion, 1)
	}
	program, err := Compile(filepath.Base(path), source)
	if err != nil {
		return Nil(), err
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		return Nil(), err
	}
	test.Cleanup(loaded.Close)
	return loaded.Function(0)
}

func runOfficialFile(test *testing.T, directory, name string) officialOutcome {
	state := newTestState(test)
	printed := &lineCounter{}
	state.SetOutput(printed)
	if err := state.SetLimits(3_000_000_000, 200_000); err != nil {
		test.Fatal(err)
	}
	if err := state.SetMemoryLimit(1 << 30); err != nil {
		test.Fatal(err)
	}
	// nearly every file requires a library or one of the two modules that are files of the suite,
	// which require finds in the suite's directory.
	// a file the test itself wrote is in the directory it writes to.
	written := test.TempDir()
	modules := Package(func(name string) ([]byte, error) {
		if filepath.IsAbs(name) {
			return os.ReadFile(name)
		}
		if contents, err := os.ReadFile(filepath.Join(written, name)); err == nil {
			return contents, nil
		}
		return os.ReadFile(filepath.Join(directory, name))
	})
	libraries := append([]Library{Base, Coroutine, Debug, modules}, StandardLibraries...)
	libraries = append(libraries, SystemLibraries(written)...)
	environment := newTestEnvironment(test, state, libraries...)
	// the suite's own switches: no tests that depend on the platform, and none that run long.
	for _, flag := range []string{"_port", "_soft", "_nomsg"} {
		key, _ := state.String(flag)
		if err := state.Set(environment, key, Boolean(true)); err != nil {
			test.Fatal(err)
		}
	}
	function, err := officialModule(test, state, environment, filepath.Join(directory, name))
	if err == nil {
		_, err = state.Call(function, nil, nil)
	}
	outcome := officialOutcome{Passed: err == nil, Printed: printed.lines}
	if err != nil {
		outcome.Reason = err.Error()
		var located *SourceError
		if errors.As(err, &located) {
			outcome.Reason = scriptMessage(located)
		}
		if match := officialPosition.FindStringSubmatch(outcome.Reason); match != nil {
			outcome.Position, outcome.Reason = match[1], outcome.Reason[len(match[0]):]
		}
	}
	return outcome
}

// TestOfficialSuite runs each file of C Lua's test suite as far as it goes and compares that
// with what is recorded: a file may get further than its record, never less far. the record is
// rewritten with LUA_UPDATE_BASELINE=1, which is how progress is kept.
func TestOfficialSuite(test *testing.T) {
	directory := officialSuitePath(test)
	paths, err := filepath.Glob(filepath.Join(directory, "*.lua"))
	if err != nil {
		test.Fatal(err)
	}
	sort.Strings(paths)
	recorded := map[string]officialOutcome{}
	if content, err := os.ReadFile(officialSuiteBaseline); err == nil {
		if err := json.Unmarshal(content, &recorded); err != nil {
			test.Fatal(err)
		}
	}
	update, current := os.Getenv("LUA_UPDATE_BASELINE") != "", map[string]officialOutcome{}
	for _, path := range paths {
		name := filepath.Base(path)
		if _, excluded := officialSuiteExcluded[name]; excluded {
			continue
		}
		test.Run(name, func(test *testing.T) {
			outcome := runOfficialFile(test, directory, name)
			current[name] = outcome
			expected, known := recorded[name]
			switch {
			case update:
			case !known:
				test.Errorf("no record; got %+v", outcome)
			case expected.Passed && !outcome.Passed:
				test.Errorf("passed before; now stops at %s: %s", outcome.Position, outcome.Reason)
			case !outcome.Passed && outcome.Printed < expected.Printed:
				test.Errorf("printed %d lines before; now stops after %d at %s: %s", expected.Printed,
					outcome.Printed, outcome.Position, outcome.Reason)
			case outcome != expected:
				test.Logf("differs from the record, and is no worse: %+v", outcome)
			}
		})
	}
	if !update {
		return
	}
	content, err := json.MarshalIndent(current, "", "\t")
	if err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(officialSuiteBaseline, append(content, '\n'), 0o644); err != nil {
		test.Fatal(err)
	}
}
