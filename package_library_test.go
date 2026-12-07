package lua_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/magisterai/lua"
	"github.com/magisterai/lua/library"
)

// modules is a host's files, and counts how often each is read.
type modules struct {
	files map[string]string
	read  map[string]int
}

func (source *modules) open(name string) ([]byte, error) {
	contents, found := source.files[name]
	if !found {
		return nil, errors.New("no such file")
	}
	source.read[name]++
	return []byte(contents), nil
}

func moduleEnvironment(test *testing.T, files map[string]string) (*lua.State, lua.Value, *modules) {
	test.Helper()
	source := &modules{files: files, read: map[string]int{}}
	state, environment := newEnvironment(test, lua.Base, lua.Debug, library.String, lua.Package(source.open))
	return state, environment, source
}

// require finds a module where package.path says, through the function the host gave, loads it
// once, and tells the module its name and where it was found.
func TestRequireReadsModulesThroughTheHost(test *testing.T) {
	state, environment, source := moduleEnvironment(test, map[string]string{
		"./one.lua":         `local name, where = ...; counted = (counted or 0) + 1; return {name = name, where = where}`,
		"./nested/init.lua": `return "init of " .. ...`,
		"./a/b.lua":         `return require("one").name .. " seen from a.b"`,
		"lib/other.lua":     `return "found on another path"`,
	})
	results, err := runHostSource(test, state, environment, `local one, where = require("one")
		local again, none = require("one")
		package.path = package.path .. ";lib/?.lua"
		local other, otherWhere = require("other")
		return one.name, one.where, where, again == one, none, counted, require("nested"), require("a.b"),
			other, otherWhere, package.searchpath("a.b", package.path),
			package.loaded.one == one, package.loaded.string == string`)
	if err != nil {
		test.Fatal(err)
	}
	for index, expected := range map[int]string{0: "one", 1: "./one.lua", 2: "./one.lua", 6: "init of nested",
		7: "one seen from a.b", 8: "found on another path", 9: "lib/other.lua", 10: "./a/b.lua"} {
		if text := hostText(test, state, results[index]); text != expected {
			test.Errorf("result %d is %q, expected %q", index, text, expected)
		}
	}
	if !results[3].Truth() || results[4] != lua.Nil() || results[5] != lua.Integer(1) || !results[11].Truth() ||
		!results[12].Truth() {
		test.Fatalf("a module was loaded more than once, or is not where require keeps it: %v", results)
	}
	if source.read["./one.lua"] != 1 {
		test.Fatalf("the file of a module was read %d times", source.read["./one.lua"])
	}
}

func TestRequireReportsWhatItCouldNotLoad(test *testing.T) {
	state, environment, _ := moduleEnvironment(test, map[string]string{
		"./broken.lua":  "local x = = 1",
		"./failing.lua": `error("raised while loading", 0)`,
		"./huge.lua":    strings.Repeat("-- padding\n", 100_000),
	})
	results, err := runHostSource(test, state, environment, `local function message(name)
			return select(2, pcall(require, name))
		end
		return message("missing"), message("broken"), message("failing"), message("huge"), package.loaded.broken`)
	if err != nil {
		test.Fatal(err)
	}
	for index, expected := range []string{
		"module 'missing' not found:\n\tno field package.preload['missing']\n\tno file './missing.lua'\n" +
			"\tno file './missing/init.lua'\n\tno file './missing.so'",
		"error loading module 'broken' from file './broken.lua':\n\t./broken.lua:1: unexpected symbol near '='",
		"raised while loading",
		"error loading module 'huge' from file './huge.lua':\n\tchunk exceeds the source size limit",
	} {
		if text := hostText(test, state, results[index]); !strings.HasSuffix(text, expected) {
			test.Errorf("message %d is %q, expected to end %q", index, text, expected)
		}
	}
	if results[4] != lua.Nil() {
		test.Fatal("a module that failed to load is recorded as loaded")
	}
}

// compiling a module is charged as load charges it, a module may be a dumped chunk, and without
// a way to read files require finds only what is preloaded.
func TestRequireWithinLimitsAndWithoutFiles(test *testing.T) {
	state, environment, source := moduleEnvironment(test, map[string]string{
		"./large.lua": strings.Repeat("local x = 1\n", 5_000) + "return true",
	})
	if err := state.SetLimits(10_000, 100); err != nil {
		test.Fatal(err)
	}
	_, err := runHostSource(test, state, environment, `return require("large")`)
	if !errors.Is(err, lua.ErrInstructionLimit) {
		test.Fatalf("a module of 60,000 bytes was compiled within 10,000 instructions: %v", err)
	}
	if err := state.SetLimits(10_000_000, 100); err != nil {
		test.Fatal(err)
	}
	dump, err := runHostSource(test, state, environment, `return string.dump(function(...) return "dumped: " .. ... end)`)
	if err != nil {
		test.Fatal(err)
	}
	source.files["./binary.lua"] = hostText(test, state, dump[0])
	results, err := runHostSource(test, state, environment, `return require("binary")`)
	if err != nil || hostText(test, state, results[0]) != "dumped: binary" {
		test.Fatalf("a module that is a dumped chunk: %v %v", results, err)
	}
	bare, empty := newEnvironment(test, lua.Base, lua.Package(nil))
	results, err = runHostSource(test, bare, empty, `package.preload.only = function() return "preloaded" end
		return require("only"), pcall(require, "elsewhere"), package.searchpath("x", "./?.lua")`)
	if err != nil || hostText(test, bare, results[0]) != "preloaded" || results[1].Truth() || results[2] != lua.Nil() {
		test.Fatalf("require without files: %v %v", results, err)
	}
}

// the two globals are members a host can choose between, and the functions in the table are
// named in errors as the reference names them.
func TestThePackageLibraryIsChosenLikeAnyOther(test *testing.T) {
	state, environment := newEnvironment(test, lua.Base, lua.Package(nil).Only("require"))
	results, err := runHostSource(test, state, environment, `return package, type(require), pcall(require, "x")`)
	if err != nil || results[0] != lua.Nil() || hostText(test, state, results[1]) != "function" || results[2].Truth() {
		test.Fatalf("require without the package table: %v %v", results, err)
	}
	state, environment = newEnvironment(test, lua.Base, lua.Package(nil))
	results, err = runHostSource(test, state, environment, `return select(3, pcall(pcall, package.searchpath)),
		select(2, pcall(require))`)
	if err != nil {
		test.Fatal(err)
	}
	const expected = "bad argument #1 to 'package.searchpath' (string expected, got no value)"
	if text := hostText(test, state, results[0]); text != expected {
		test.Fatalf("a function of the package table is named %q", text)
	}
}

// loadfile and dofile read a file of lua through the host, as require does, and a state whose
// host reads no files has none to find.
func TestFilesOfLuaAreReadThroughTheHost(test *testing.T) {
	source := &modules{read: map[string]int{}, files: map[string]string{
		"main.lua":     "local a, b = ...; return 'main', a, b",
		"script":       "#!/usr/bin/lua\nreturn debug.getinfo(1, 'l').currentline",
		"broken.lua":   "local x = = 1",
		"failing.lua":  `error("raised in the file")`,
		"yielding.lua": "local got = coroutine.yield('from the file'); return got .. ' back'",
		"global.lua":   "return x",
		"marked.lua":   "\xef\xbb\xbfreturn 'after the mark'",
	}}
	state, environment := newEnvironment(test, lua.Base, lua.Coroutine, lua.Debug, library.String,
		lua.Package(source.open))
	results, err := runHostSource(test, state, environment, `local function message(...) return (select(2, pcall(...))) end
		local co = coroutine.wrap(dofile)
		local chunk = string.dump(loadfile("main.lua"))
		return tostring(select("#", dofile("main.lua"))), (select(2, loadfile("main.lua")("x", "y"))),
			tostring(dofile("script")),
			(select(2, loadfile("broken.lua"))), message(dofile, "broken.lua"), message(dofile, "failing.lua"),
			(select(2, loadfile("missing.lua"))), message(dofile, "missing.lua"), co("yielding.lua"), co("sent"),
			loadfile("global.lua", "t", {x = "from the environment given"})(), (select(2, loadfile("main.lua", "b"))),
			message(loadfile, "main.lua", "B"), dofile("marked.lua"), type(loadfile("main.lua")), message(loadfile, {})`)
	if err != nil {
		test.Fatal(err)
	}
	for index, expected := range []string{
		"3", "x", "2", "broken.lua:1: unexpected symbol near '='", "broken.lua:1: unexpected symbol near '='",
		"failing.lua:1: raised in the file", "cannot open missing.lua: no such file",
		"cannot open missing.lua: no such file", "from the file", "sent back", "from the environment given",
		"attempt to load a text chunk (mode is 'b')", "bad argument #2 to 'loadfile' (invalid mode)", "after the mark",
		"function", "bad argument #1 to 'loadfile' (string expected, got table)",
	} {
		if text := hostText(test, state, results[index]); text != expected {
			test.Errorf("result %d is %q, expected %q", index, text, expected)
		}
	}
	bare, bareEnvironment := newEnvironment(test, lua.Base, lua.Package(nil))
	results, err = runHostSource(test, bare, bareEnvironment, `return (select(2, loadfile("/etc/passwd"))),
		select(2, pcall(dofile, "/etc/passwd"))`)
	if err != nil {
		test.Fatal(err)
	}
	for index := range results {
		if text := hostText(test, bare, results[index]); text != "cannot open /etc/passwd: No such file or directory" {
			test.Errorf("without a way to read files, result %d is %q", index, text)
		}
	}
}

// with no name, loadfile and dofile read standard input, which the host is asked for under the
// empty name. a host that has none to give is answered in the reference's words.
func TestStandardInputIsAFileTheHostNames(test *testing.T) {
	source := &modules{read: map[string]int{}, files: map[string]string{
		"": "return debug.getinfo(1, 'S').source, ...",
	}}
	state, environment := newEnvironment(test, lua.Base, lua.Debug, lua.Package(source.open))
	results, err := runHostSource(test, state, environment,
		`return dofile(), select(2, loadfile()("passed")), select("#", loadfile(nil, "t")())`)
	if err != nil {
		test.Fatal(err)
	}
	texts := func(values []lua.Value) string {
		joined := make([]string, len(values))
		for index, value := range values {
			joined[index], _ = state.ToText(value)
		}
		return strings.Join(joined, "|")
	}
	if actual := texts(results); actual != "=stdin|passed|1" {
		test.Fatalf("standard input as a file: %q", actual)
	}
	state, environment = newEnvironment(test, lua.Base, lua.Package(nil))
	results, err = runHostSource(test, state, environment, `return select(2, loadfile()), select(2, pcall(dofile))`)
	if err != nil {
		test.Fatal(err)
	}
	if actual := texts(results); actual != "cannot read stdin|cannot read stdin" {
		test.Fatalf("standard input a host does not give: %q", actual)
	}
}

// the registry is one table for the whole of a state, which a library reaches from any
// environment and a script reaches through the debug library.
func TestTheRegistryIsTheStates(test *testing.T) {
	state, environment := newEnvironment(test, lua.Base, lua.Debug)
	if _, err := state.Retain(environment); err != nil {
		test.Fatal(err)
	}
	registry, err := state.Registry()
	if err != nil {
		test.Fatal(err)
	}
	again, err := state.Registry()
	if err != nil || again != registry {
		test.Fatalf("the registry is not the same table twice: %v", err)
	}
	key, _ := state.String("kept by a library")
	if err := state.Set(registry, key, lua.Integer(7)); err != nil {
		test.Fatal(err)
	}
	if _, err := state.Collect(); err != nil {
		test.Fatal(err)
	}
	results, err := runHostSource(test, state, environment, `return debug.getregistry()["kept by a library"]`)
	if err != nil || results[0] != lua.Integer(7) {
		test.Fatalf("a script finds %v in the registry: %v", results, err)
	}
}
