package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// the tests run the command as a program of its own, built once.
var commandPath string

func TestMain(run *testing.M) {
	directory, err := os.MkdirTemp("", "lua-command-")
	if err != nil {
		panic(err)
	}
	commandPath = filepath.Join(directory, "lua")
	if runtime.GOOS == "windows" {
		commandPath += ".exe"
	}
	if output, err := exec.Command("go", "build", "-o", commandPath, ".").CombinedOutput(); err != nil {
		panic(string(output))
	}
	status := run.Run()
	_ = os.RemoveAll(directory)
	os.Exit(status)
}

// an outcome is what a run of an interpreter wrote and the status it ended with.
type outcome struct {
	Output string `json:"output"`
	Errors string `json:"errors"`
	Status int    `json:"status"`
}

// the files every run finds in its directory.
var commandFiles = map[string]string{
	"fails.lua":   "local function fail() error(\"boom\") end\nprint(\"arguments\", ...)\nfail()\n",
	"broken.lua":  "print(1)\nx = = 2\n",
	"module.lua":  "print(\"loading\", ...)\nreturn {value = 15}\n",
	"first.lua":   "#!/usr/bin/env lua\nprint(\"line\", debug.getinfo(1, \"l\").currentline)\n",
	"marked.lua":  "\xef\xbb\xbfprint(\"after the mark\")\n",
	"spins.lua":   "local count = 0\nwhile true do\n\tcount = count + 1\nend\n",
	"started.lua": "started = (started or 0) + 1\n",
	"finalize.lua": "setmetatable({}, {__gc = function() print(\"last\") end})\n" +
		"setmetatable({}, {__gc = function() print(\"first\") os.exit(4, true) end})\n",
	"closes.lua": "local outer <close> = setmetatable({}, {__close = function(_, e) print(\"outer\", e) end})\n" +
		"local function inner()\n\tlocal held <close> = setmetatable({}, {__close = function() print(\"inner\") end})\n" +
		"\tpcall(os.exit, 3, true)\nend\ninner()\nprint(\"not reached\")\n",
}

// runInterpreter runs an interpreter under the name "lua", in a directory of its own that
// holds the files, with nothing of the tester's environment but the path.
func runInterpreter(test *testing.T, executable, input string, environment, arguments []string) outcome {
	test.Helper()
	directory := test.TempDir()
	for name, contents := range commandFiles {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(contents), 0o644); err != nil {
			test.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, executable, arguments...)
	command.Args[0] = "lua"
	command.Dir = directory
	command.Env = append([]string{"PATH=" + os.Getenv("PATH")}, environment...)
	command.Stdin = strings.NewReader(input)
	var output, problems bytes.Buffer
	command.Stdout, command.Stderr = &output, &problems
	err := command.Run()
	var ended *exec.ExitError
	if err != nil && !errors.As(err, &ended) {
		test.Fatalf("lua %q: %v", arguments, err)
	}
	result := outcome{Output: output.String(), Errors: problems.String(), Status: command.ProcessState.ExitCode()}
	if runtime.GOOS == "windows" {
		// the standard files are in text mode there, as a C program's are.
		result.Output = strings.ReplaceAll(result.Output, "\r\n", "\n")
		result.Errors = strings.ReplaceAll(result.Errors, "\r\n", "\n")
	}
	return result
}

// a commandCase is a command line whose outcome the reference decides.
type commandCase struct {
	name        string
	input       string
	environment []string
	arguments   []string
}

var commandCases = []commandCase{
	{name: "a statement", arguments: []string{"-e", "print(1 + 1)"}},
	{name: "statements share globals", arguments: []string{"-e", "x = 1", "-ex = x + 1", "-e", "print(x)"}},
	{name: "a script and its arguments", arguments: []string{"fails.lua", "a", "b"}},
	{name: "a script that does not compile", arguments: []string{"broken.lua"}},
	{name: "a script that is not there", arguments: []string{"absent.lua"}},
	{name: "a first line for the shell", arguments: []string{"first.lua"}},
	{name: "a mark of byte order", arguments: []string{"marked.lua"}},
	{name: "the table arg", arguments: []string{"-e", "print(#arg, arg[0], arg[1], arg[2], arg[-1])", "fails.lua"}},
	{name: "arg without a script", arguments: []string{"-e", "print(#arg, arg[0], arg[1], arg[2], arg[-1])"}},
	{name: "arg replaced", arguments: []string{"-e", "arg = 1", "fails.lua"}},
	{name: "arguments read from arg", arguments: []string{"-e", "arg[1] = 100", "-"}, input: "print(...)"},
	{name: "standard input", input: "print(10)\nprint(2)\n"},
	{name: "standard input fails", input: "error('from input')\n"},
	{name: "standard input named", arguments: []string{"-", "-h", "x"}, input: "print(arg[1], ...)"},
	{name: "a file named -", arguments: []string{"--", "-"}, input: "print(1)"},
	{name: "a script after --", arguments: []string{"--", "fails.lua", "x"}},
	{name: "an option after --", arguments: []string{"--", "-i"}},
	{name: "input shared with io.read", arguments: []string{"-"}, input: "x = io.read('l')\ntaken\nprint(x)\n"},
	{name: "input as a file to run", arguments: []string{"-e", "print(dofile()) print(io.read('a') == '')"},
		input: "print('ran') return 1, 2\n"},
	{name: "input as a file to load", arguments: []string{"-e", "print(loadfile(nil, 't')()) print(type(loadfile()))"},
		input: "return debug.getinfo(1, 'S').source\n"},
	{name: "an error value that is a table", arguments: []string{"-e", "error({})"}},
	{name: "an error value described", arguments: []string{"-e",
		"error(setmetatable({}, {__tostring = function() return 'described' end}))"}},
	{name: "an error value described where it was raised", arguments: []string{"-e",
		"error(setmetatable({}, {__tostring = function() return tostring(debug.getinfo(4).currentline) end}))"}},
	{name: "an error with no position", arguments: []string{"-e", "error('plain', 0)"}},
	{name: "an error with no value", arguments: []string{"-e", "error()"}},
	{name: "an error of the runtime", arguments: []string{"-e", "local t = nil; print(t.x)"}},
	{name: "an error far down", arguments: []string{"-e",
		"local function deep(n) if n == 0 then error('bottom') end deep(n - 1) end deep(30)"}},
	{name: "an error in a coroutine", arguments: []string{"-e", "coroutine.wrap(function() error('inside') end)()"}},
	{name: "an error under a function called from C", arguments: []string{"-e",
		"table.sort({3, 2, 1}, function() error('in sort') end)"}},
	{name: "an error after one caught", arguments: []string{"-e",
		"print(xpcall(error, function(m) return 'handled ' .. m end, 'x')) error('after')"}},
	{name: "a traceback asked for", arguments: []string{"-e", "print(debug.traceback('here'))"}},
	{name: "what a chunk returns is dropped", arguments: []string{"-e", "return 1, 2"}},
	{name: "the paths", arguments: []string{"-e", "print(package.path) print(package.cpath)"}},
	{name: "the paths from the environment", environment: []string{"LUA_PATH=x;;y", "LUA_CPATH=;;"},
		arguments: []string{"-e", "print(package.path) print(package.cpath)"}},
	{name: "the paths for this version", environment: []string{"LUA_PATH_5_5=v", "LUA_PATH=x", "LUA_CPATH_5_5=c"},
		arguments: []string{"-e", "print(package.path) print(package.cpath)"}},
	{name: "the environment ignored", environment: []string{"LUA_PATH=x", "LUA_INIT=error('init')", "HOME=/home"},
		arguments: []string{"-E", "-e", "print(package.path, os.getenv('HOME'))"}},
	{name: "initialization", environment: []string{"LUA_INIT=started = tonumber(arg[1])"},
		arguments: []string{"-e", "print(started)", "fails.lua", "3.5"}},
	{name: "initialization for this version",
		environment: []string{"LUA_INIT_5_5=started = 10", "LUA_INIT=started = 3"},
		arguments:   []string{"-e", "print(started)"}},
	{name: "initialization from a file", environment: []string{"LUA_INIT=@started.lua"},
		arguments: []string{"-e", "print(started)"}},
	{name: "initialization fails", environment: []string{"LUA_INIT=error('in init')"},
		arguments: []string{"-e", "print(1)"}},
	{name: "libraries required", environment: []string{"LUA_PATH=./?.lua"},
		arguments: []string{"-l", "module", "-lstring", "-l", "m=math", "-e",
			"print(module.value, m.pi, string == _G.string)"}},
	{name: "a library with a version", environment: []string{"LUA_PATH=./?.lua"},
		arguments: []string{"-l", "module-v2"}},
	{name: "a library that is not there", environment: []string{"LUA_PATH=./?.lua"},
		arguments: []string{"-l", "absent"}},
	{name: "warnings are off", arguments: []string{"-e", "warn('quiet')"}},
	{name: "warnings turned on", arguments: []string{"-W", "-e",
		"warn('a', 'b') warn('@off') warn('c') warn('@on') warn('d')"}},
	{name: "warnings turned on after", arguments: []string{"-e", "warn('early')", "-W", "-e", "warn('late')"}},
	{name: "a finalizer that fails warns", arguments: []string{"-W", "-e",
		"setmetatable({}, {__gc = function() error('in a finalizer') end})"}},
	{name: "finalizers run at the end", arguments: []string{"-e",
		"setmetatable({}, {__gc = function() print('finalized') end}) io.write('not ended')"}},
	{name: "output in order", arguments: []string{"-e", "io.write('a') print('b') io.write('c\\n') io.stdout:write('d')"}},
	{name: "exit", arguments: []string{"-e", "print('before') os.exit(42) print('after')"}},
	{name: "exit with true", arguments: []string{"-e", "os.exit(true)"}},
	{name: "exit with false", arguments: []string{"-e", "os.exit(false)"}},
	{name: "exit leaves variables and finalizers", arguments: []string{"-e",
		"local held <close> = setmetatable({}, {__close = function() print('closed') end," +
			" __gc = function() print('gone') end}) os.exit(3)"}},
	{name: "exit that closes the state", arguments: []string{"closes.lua"}},
	{name: "exit from a finalizer at the end", arguments: []string{"finalize.lua"}},
	{name: "exit in a coroutine closes the main thread", arguments: []string{"-e",
		"local held <close> = setmetatable({}, {__close = function() print('main') end})" +
			" coroutine.wrap(function() local inner <close> = setmetatable({}, {__close = function()" +
			" print('coroutine') end}) os.exit(2, true) end)()"}},
	{name: "the version", arguments: []string{"-v"}},
	{name: "the version and a statement", arguments: []string{"-v", "-e", "print('then')"}},
	{name: "the version alone reads no input", arguments: []string{"-v"}, input: "print('not run')"},
	{name: "a statement alone reads no input", arguments: []string{"-e", "x = 1"}, input: "print('not run')"},
	{name: "the prompt", arguments: []string{"-i"},
		input: "1 + 1\nx = 5\nx\nprint(\nx)\nlocal y = 1\ny\nerror('raised')\n'a' .. 'b'\nreturn 1, nil, 3\n=7\nf(\n"},
	{name: "the prompt after a script", arguments: []string{"-i", "started.lua"}, input: "started\n"},
	{name: "the prompt set", arguments: []string{"-e", "_PROMPT = 'p> ' _PROMPT2 = 'c> '", "-i"}, input: "x =\n1\nx\n"},
	{name: "the prompt described", arguments: []string{"-e",
		"_PROMPT = setmetatable({}, {__tostring = function() return 'made> ' end})", "-i"}, input: "1\n"},
	{name: "the prompt shares input", arguments: []string{"-i"}, input: "io.read()\ntaken\nio.read('n')\n42\n"},
	{name: "the prompt without print", arguments: []string{"-e", "print = nil", "-i"}, input: "10\n"},
	{name: "the prompt and errors", arguments: []string{"-i"},
		input: "error({})\nerror(setmetatable({}, {__tostring = function() return 'T' end}))\nnil\nx x\n"},
	{name: "the debugger", arguments: []string{"-e", "require('debug').debug() print('went on')"},
		input: "io.stderr:write(1000)\nerror('shown')\nx x\ncont\n"},
	{name: "no option h", arguments: []string{"-h"}},
	{name: "three dashes", arguments: []string{"---"}},
	{name: "E with more", arguments: []string{"-Ex", "--"}},
	{name: "v twice", arguments: []string{"-vv"}},
	{name: "i with more", arguments: []string{"-iv"}},
	{name: "e alone", arguments: []string{"-e"}},
	{name: "e before an option", arguments: []string{"-e", "-v"}},
	{name: "l alone", arguments: []string{"-l"}},
	{name: "a statement that does not compile", arguments: []string{"-e", "a"}},
}

const commandGolden = "testdata/commands.json"

func recordedOutcomes(test *testing.T) map[string]outcome {
	test.Helper()
	recorded := map[string]outcome{}
	if content, err := os.ReadFile(commandGolden); err == nil {
		if err := json.Unmarshal(content, &recorded); err != nil {
			test.Fatal(err)
		}
	}
	return recorded
}

// the reference's first line names the reference, and its usage ends where this command's
// goes on to its own options.
const referenceVersion = "Lua 5.5.1  Copyright (C) 1994-2026 Lua.org, PUC-Rio"

func asTheReferenceWrites(actual outcome) outcome {
	actual.Output = strings.ReplaceAll(actual.Output, version, referenceVersion)
	actual.Errors = strings.ReplaceAll(actual.Errors, ownUsage, "")
	return actual
}

// every command line does here what C Lua's interpreter did for it: what is written to each
// output, and the status.
func TestCommandLinesAsTheReference(test *testing.T) {
	recorded := recordedOutcomes(test)
	for _, each := range commandCases {
		test.Run(each.name, func(test *testing.T) {
			test.Parallel()
			expected, found := recorded[each.name]
			if !found {
				test.Fatal("no outcome recorded; run the reference test with LUA_UPDATE_GOLDEN=1")
			}
			actual := asTheReferenceWrites(runInterpreter(test, commandPath, each.input, each.environment, each.arguments))
			if actual != expected {
				test.Fatalf("lua %q\nGo:    %+v\nC Lua: %+v", each.arguments, actual, expected)
			}
		})
	}
}

// with LUA_REFERENCE naming C Lua's interpreter, the recorded outcomes are compared with what
// it does, and with LUA_UPDATE_GOLDEN they are written anew.
func TestReferenceCommandLines(test *testing.T) {
	executable := os.Getenv("LUA_REFERENCE")
	if executable == "" {
		test.Skip("LUA_REFERENCE does not name C Lua's interpreter")
	}
	recorded, current := recordedOutcomes(test), map[string]outcome{}
	for _, each := range commandCases {
		current[each.name] = runInterpreter(test, executable, each.input, each.environment, each.arguments)
	}
	if os.Getenv("LUA_UPDATE_GOLDEN") != "" {
		content, err := json.MarshalIndent(current, "", "\t")
		if err != nil {
			test.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(commandGolden), 0o755); err != nil {
			test.Fatal(err)
		}
		if err := os.WriteFile(commandGolden, append(content, '\n'), 0o644); err != nil {
			test.Fatal(err)
		}
		return
	}
	for name, outcome := range current {
		if recorded[name] != outcome {
			test.Errorf("%s\nrecorded: %+v\nC Lua:    %+v", name, recorded[name], outcome)
		}
	}
	if len(recorded) != len(current) {
		test.Errorf("%d outcomes are recorded for %d command lines", len(recorded), len(current))
	}
}

// the options of this command alone: limits on a script, the libraries it is given, and
// compiling without running.
func TestOptionsOfThisCommand(test *testing.T) {
	stopped := func(reason string) outcome {
		return outcome{Status: 1, Errors: "lua: spins.lua:3: " + reason + "\nstack traceback:\n" +
			"\tspins.lua:3: in main chunk\n\t[C]: in ?\n"}
	}
	for _, each := range []struct {
		name      string
		arguments []string
		expected  outcome
	}{
		{"a deadline", []string{"--timeout=50ms", "spins.lua"}, stopped("context deadline exceeded")},
		{"a count of instructions", []string{"--instructions=1000", "spins.lua"}, stopped("instruction limit exceeded")},
		{"a deadline is not caught", []string{"--timeout=50ms", "-e", "print(pcall(function() while true do end end))"},
			outcome{Status: 1, Errors: "lua: (command line):1: context deadline exceeded\nstack traceback:\n" +
				"\t(command line):1: in function <(command line):1>\n\t[C]: in global 'pcall'\n" +
				"\t(command line):1: in main chunk\n\t[C]: in ?\n"}},
		{"memory", []string{"--memory=1m", "-e", "local t = {} for i = 1, 1e7 do t[i] = i end"},
			outcome{Status: 1, Errors: "lua: (command line):1: memory limit exceeded\nstack traceback:\n" +
				"\t(command line):1: in main chunk\n\t[C]: in ?\n"}},
		{"within the limits", []string{"--timeout=1m", "--instructions=100000", "--memory=64m", "-e", "print('ran')"},
			outcome{Output: "ran\n"}},
		{"libraries chosen", []string{"--libraries=base,string", "-e", "print(io, os, require, debug, ('x'):rep(2))"},
			outcome{Output: "nil\tnil\tnil\tnil\txx\n"}},
		{"a traceback without the debug library", []string{"--libraries=base", "-e", "error('still traced')"},
			outcome{Status: 1, Errors: "lua: (command line):1: still traced\nstack traceback:\n\t[C]: in global 'error'\n" +
				"\t(command line):1: in main chunk\n\t[C]: in ?\n"}},
		{"a library that does not exist", []string{"--libraries=base,nosuch", "-e", "x = 1"}, outcome{Status: 1,
			Errors: "lua: no library 'nosuch': the libraries are base, coroutine, debug, package, string, table, math, " +
				"utf8, io, os\n"}},
		{"syntax checked", []string{"--parse", "spins.lua", "fails.lua"}, outcome{}},
		{"syntax refused", []string{"--parse", "spins.lua", "broken.lua"},
			outcome{Status: 1, Errors: "lua: broken.lua:2: unexpected symbol near '='\n"}},
		{"nothing to check", []string{"--parse"}, outcome{Status: 1, Errors: "lua: no script to compile\n"}},
	} {
		test.Run(each.name, func(test *testing.T) {
			test.Parallel()
			if actual := runInterpreter(test, commandPath, "", nil, each.arguments); actual != each.expected {
				test.Fatalf("lua %q\nactual:   %+v\nexpected: %+v", each.arguments, actual, each.expected)
			}
		})
	}
	listed := runInterpreter(test, commandPath, "", nil, []string{"--list", "started.lua"})
	if listed.Status != 0 || !strings.HasPrefix(listed.Output, "routine 0:") ||
		!strings.Contains(listed.Output, "started") {
		test.Fatalf("a listing: %+v", listed)
	}
	for _, argument := range []string{"--timeout=soon", "--timeout", "--instructions=0", "--memory=12q", "--parse=1",
		"--unknown"} {
		refused := runInterpreter(test, commandPath, "", nil, []string{argument, "-e", "print('ran')"})
		if refused.Status != 1 || refused.Output != "" || !strings.Contains(refused.Errors, "'"+argument+"'") ||
			!strings.HasSuffix(refused.Errors, ownUsage) {
			test.Errorf("lua %s: %+v", argument, refused)
		}
	}
}

// a script that waits for standard input, and a prompt that waits for a line, end with the time
// the run was given, though the input never gives anything.
func TestADeadlineEndsAWaitForStandardInput(test *testing.T) {
	for name, arguments := range map[string][]string{
		"a script":   {"--timeout=200ms", "-e", "local line, why = io.read() print(line, why) while true do end"},
		"the prompt": {"--timeout=200ms", "-i"},
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			reading, writing, err := os.Pipe()
			if err != nil {
				test.Fatal(err)
			}
			defer reading.Close()
			defer writing.Close()
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			command := exec.CommandContext(ctx, commandPath, arguments...)
			command.Args[0] = "lua"
			command.Stdin = reading
			var output, problems bytes.Buffer
			command.Stdout, command.Stderr = &output, &problems
			err = command.Run()
			if ctx.Err() != nil || command.ProcessState.ExitCode() != 1 ||
				!strings.Contains(problems.String(), "context deadline exceeded") {
				test.Fatalf("%v\noutput: %q\nerrors: %q", err, output.String(), problems.String())
			}
			if name == "a script" && !strings.HasPrefix(output.String(), "nil\tcontext deadline exceeded") {
				test.Fatalf("what the read gave the script: %q", output.String())
			}
		})
	}
}

// an interrupt from the keyboard raises an error in the script, which the script may catch
// and go on from.
func TestAnInterruptIsAnErrorTheScriptCatches(test *testing.T) {
	if runtime.GOOS == "windows" {
		test.Skip("no interrupt can be sent to a process on Windows")
	}
	command := exec.Command(commandPath, "-e",
		"print(pcall(function() print('running') while true do end end)) print('went on')")
	command.Args[0] = "lua"
	output, err := command.StdoutPipe()
	if err != nil {
		test.Fatal(err)
	}
	if err := command.Start(); err != nil {
		test.Fatal(err)
	}
	lines := bufio.NewScanner(output)
	if !lines.Scan() || lines.Text() != "running" {
		test.Fatalf("before the interrupt: %q", lines.Text())
	}
	if err := command.Process.Signal(os.Interrupt); err != nil {
		test.Fatal(err)
	}
	var rest []string
	for lines.Scan() {
		rest = append(rest, lines.Text())
	}
	if err := command.Wait(); err != nil {
		test.Fatal(err)
	}
	if expected := "false\t(command line):1: interrupted!|went on"; strings.Join(rest, "|") != expected {
		test.Fatalf("after the interrupt: %q", rest)
	}
}
