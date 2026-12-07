package library

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/magisterai/lua"
)

// a memoryFile is a file a host keeps for a script: bytes under a name, and a position.
type memoryFile struct {
	system   *memoryFiles
	name     string
	position int
	appends  bool
	closed   bool
}

// memoryFiles is a host's own file system, which is all a script it is given can reach.
type memoryFiles struct {
	contents map[string][]byte
	opened   []*memoryFile
}

func (system *memoryFiles) open(name string, flag int) (File, error) {
	if _, exists := system.contents[name]; !exists {
		if flag&os.O_CREATE == 0 {
			return nil, fs.ErrNotExist
		}
		system.contents[name] = nil
	}
	if flag&os.O_TRUNC != 0 {
		system.contents[name] = nil
	}
	file := &memoryFile{system: system, name: name, appends: flag&os.O_APPEND != 0}
	system.opened = append(system.opened, file)
	return file, nil
}

func (file *memoryFile) Read(buffer []byte) (int, error) {
	contents := file.system.contents[file.name]
	if file.position >= len(contents) {
		return 0, io.EOF
	}
	count := copy(buffer, contents[file.position:])
	file.position += count
	return count, nil
}

func (file *memoryFile) Write(buffer []byte) (int, error) {
	contents := file.system.contents[file.name]
	if file.appends {
		file.position = len(contents)
	}
	if grown := file.position + len(buffer); grown > len(contents) {
		contents = append(contents, make([]byte, grown-len(contents))...)
	}
	copy(contents[file.position:], buffer)
	file.system.contents[file.name] = contents
	file.position += len(buffer)
	return len(buffer), nil
}

func (file *memoryFile) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += int64(file.position)
	case io.SeekEnd:
		offset += int64(len(file.system.contents[file.name]))
	}
	if offset < 0 {
		return 0, syscall.EINVAL
	}
	file.position = int(offset)
	return offset, nil
}

func (file *memoryFile) Close() error {
	file.closed = true
	return nil
}

func (system *memoryFiles) stillOpen() int {
	count := 0
	for _, file := range system.opened {
		if !file.closed {
			count++
		}
	}
	return count
}

// run runs source with the base library and the libraries given, and returns its results as
// text.
func run(test *testing.T, state *lua.State, source string, libraries ...lua.Library) []string {
	test.Helper()
	environment, err := state.NewEnvironment(append([]lua.Library{lua.Base, String, Table}, libraries...)...)
	if err != nil {
		test.Fatal(err)
	}
	values, err := runIn(test, state, environment, source)
	if err != nil {
		test.Fatal(err)
	}
	return described(state, values)
}

// described is values as a script would print them.
func described(state *lua.State, values []lua.Value) []string {
	texts := make([]string, len(values))
	for index, value := range values {
		switch value.Kind() {
		case lua.NilKind:
			texts[index] = "nil"
		case lua.BooleanKind:
			texts[index] = strconv.FormatBool(value.Truth())
		default:
			texts[index], _ = state.ToText(value)
		}
	}
	return texts
}

func expect(test *testing.T, got []string, expected ...string) {
	test.Helper()
	if strings.Join(got, " | ") != strings.Join(expected, " | ") {
		test.Fatalf("got %q, expected %q", got, expected)
	}
}

func TestAScriptReachesTheFilesItsHostGivesIt(test *testing.T) {
	system := &memoryFiles{contents: map[string][]byte{"notes.txt": []byte("first\nsecond\n")}}
	state := newState(test)
	got := run(test, state, `local lines = {}
		for line in io.lines("notes.txt") do lines[#lines + 1] = line end
		local file = assert(io.open("report.txt", "w"))
		file:write(#lines, " lines: ", table.concat(lines, ", "))
		file:close()
		local log = assert(io.open("notes.txt", "a"))
		log:write("third\n")
		log:close()
		local update = assert(io.open("notes.txt", "r+"))
		update:seek("set", 6)
		update:write("SECOND")
		update:seek("set")
		return update:read("a"), io.open("elsewhere.txt"), (select(2, io.open("elsewhere.txt")))`,
		IO(Files{Open: system.open}))
	expect(test, got, "first\nSECOND\nthird\n", "nil", "elsewhere.txt: No such file or directory")
	if report := string(system.contents["report.txt"]); report != "2 lines: first, second" {
		test.Fatalf("the host finds %q in the file the script wrote", report)
	}
}

// a host that gives the library nothing gives a script nothing: every way to a file, a command
// or the terminal says so, and none of them reaches the machine.
func TestWithheldFilesAreRefused(test *testing.T) {
	state := newState(test)
	got := run(test, state, `local function message(...) return (select(2, pcall(...))) end
		local opened, why, number = io.open("/etc/passwd")
		return opened, why, number, select(2, io.tmpfile()), message(io.popen, "ls"), message(io.lines, "/etc/passwd"),
			select(2, io.write("x")), select(2, io.read()), select(2, io.stderr:write("x")), io.type(io.stdout)`,
		IO(Files{}))
	expect(test, got, "nil", "/etc/passwd: Permission denied", "13", "Permission denied", "'popen' not supported",
		"cannot open file '/etc/passwd' (Permission denied)", "Bad file descriptor", "Bad file descriptor",
		"Bad file descriptor", "file")
}

func TestStandardFilesAreTheHosts(test *testing.T) {
	var output, failures bytes.Buffer
	state := newState(test)
	got := run(test, state, `local first, number = io.read("l", "n")
		io.write("read ", first, " and ", number, "\n")
		io.stderr:write("a complaint")
		local rest = io.stdin:read("a")
		return rest, io.read(), io.stdout:seek(), select(2, io.stdout:close())`,
		IO(Files{Input: strings.NewReader("a line\n42 and the rest"), Output: &output, Error: &failures}))
	expect(test, got, " and the rest", "nil", "nil", "cannot close standard file")
	if output.String() != "read a line and 42\n" || failures.String() != "a complaint" {
		test.Fatalf("the host was written %q and %q", output.String(), failures.String())
	}
}

// what a script writes to a file waits in the file's buffer, and reaches the host's file when
// the buffer fills, when the script flushes or closes, and when the file or the state goes.
func TestBufferedOutputReachesTheFile(test *testing.T) {
	system := &memoryFiles{contents: map[string][]byte{}}
	state := newState(test)
	environment, err := state.NewEnvironment(lua.Base, String, IO(Files{Open: system.open}))
	if err != nil {
		test.Fatal(err)
	}
	step := func(source string, name string, expected int) {
		test.Helper()
		if _, err := runIn(test, state, environment, source); err != nil {
			test.Fatal(err)
		}
		if length := len(system.contents[name]); length != expected {
			test.Fatalf("after %q the file holds %d bytes, expected %d", source, length, expected)
		}
	}
	step(`a = io.open("a", "w"); a:write("12345")`, "a", 0)
	step(`a:flush()`, "a", 5)
	step(`a:write(string.rep("x", 5000))`, "a", 5005)
	step(`a:write("tail")`, "a", 5005)
	step(`a:close()`, "a", 5009)
	step(`b = io.open("b", "w"); b:write("dropped by the script"); b = nil`, "b", 0)
	collect(test, state)
	collect(test, state)
	if string(system.contents["b"]) != "dropped by the script" || system.stillOpen() != 0 {
		test.Fatalf("a collected file left %q, with %d files open", system.contents["b"], system.stillOpen())
	}
	step(`c = io.open("c", "w"); c:write("held when the state closes")`, "c", 0)
	if _, err := state.Close(); err != nil {
		test.Fatal(err)
	}
	if string(system.contents["c"]) != "held when the state closes" || system.stillOpen() != 0 {
		test.Fatalf("closing the state left %q, with %d files open", system.contents["c"], system.stillOpen())
	}
}

// a file that cannot be written says so when its buffer is, which is at the write only for a
// file that has none.
type refusingFile struct{ memoryFile }

func (*refusingFile) Write([]byte) (int, error) { return 0, syscall.ENOSPC }

func TestAFailedWriteIsReportedWhereItHappens(test *testing.T) {
	state := newState(test)
	open := func(string, int) (File, error) {
		return &refusingFile{memoryFile{system: &memoryFiles{contents: map[string][]byte{}}}}, nil
	}
	got := run(test, state, `local file = io.open("full", "w")
		local written = file:write("waits") == file
		local flushed, why, number = file:flush()
		file:setvbuf("no")
		return written, flushed, why, number, file:write("at once")`, IO(Files{Open: open}))
	expect(test, got, "true", "nil", "No space left on device", "28", "nil", "No space left on device", "28")
}

func TestOpenFilesAreChargedToTheMemoryLimit(test *testing.T) {
	system := &memoryFiles{contents: map[string][]byte{}}
	state := limitedState(test, 1<<20)
	environment, err := state.NewEnvironment(lua.Base, IO(Files{Open: system.open}))
	if err != nil {
		test.Fatal(err)
	}
	_, err = runIn(test, state, environment, `kept = {}
		for index = 1, 100000 do kept[index] = assert(io.open("file", "w")) end`)
	if !errors.Is(err, lua.ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit for files that are never closed", err)
	}
	if opened := len(system.opened); opened < 50 || opened > 200 || system.stillOpen() != opened-1 {
		test.Fatalf("%d files were opened under a 1 MiB limit, and %d are open", opened, system.stillOpen())
	}
	if _, err := runIn(test, state, environment, `kept = nil`); err != nil {
		test.Fatal(err)
	}
	collect(test, state)
	collect(test, state)
	if system.stillOpen() != 0 {
		test.Fatalf("%d files were left open", system.stillOpen())
	}
}

// a pipedCommand is a host's stand-in for a command: text to read, a record of what was
// written, and how it ended.
type pipedCommand struct {
	output  *strings.Reader
	written bytes.Buffer
	exit    Exit
	failure error
}

func (command *pipedCommand) Read(buffer []byte) (int, error)  { return command.output.Read(buffer) }
func (command *pipedCommand) Write(buffer []byte) (int, error) { return command.written.Write(buffer) }
func (command *pipedCommand) Close() error                     { return nil }
func (command *pipedCommand) Wait() (Exit, error)              { return command.exit, command.failure }
func (command *pipedCommand) Stop() error                      { return nil }

func TestCommandsAreTheHosts(test *testing.T) {
	commands := map[string]*pipedCommand{
		"list":   {output: strings.NewReader("one\ntwo\n")},
		"fail":   {output: strings.NewReader(""), exit: Exit{Code: 3}},
		"killed": {output: strings.NewReader(""), exit: Exit{Code: 15, Signaled: true}},
		"sink":   {output: strings.NewReader("")},
		"lost":   {output: strings.NewReader(""), failure: errors.New("the command was lost")},
	}
	var asked []string
	runCommand := func(command string, writing bool) (Process, error) {
		asked = append(asked, command)
		if process, known := commands[command]; known {
			return process, nil
		}
		return nil, fs.ErrNotExist
	}
	state := newState(test)
	got := run(test, state, `local list = io.popen("list")
		local text = list:read("a")
		local results = {text, list:close()}
		local function add(...)
			for index = 1, select("#", ...) do results[#results + 1] = tostring((select(index, ...))) end
		end
		add(io.popen("fail"):close())
		add(io.popen("killed"):close())
		local sink = io.popen("sink", "w")
		sink:write("into the command")
		add(sink:close())
		add(io.popen("lost"):close())
		add(io.popen("unknown"))
		return table.unpack(results)`, IO(Files{Run: runCommand}))
	expect(test, got, "one\ntwo\n", "true", "exit", "0", "nil", "exit", "3", "nil", "signal", "15", "true", "exit", "0",
		"nil", "the command was lost", "0", "nil", "unknown: No such file or directory", "2")
	if commands["sink"].written.String() != "into the command" || len(asked) != 6 {
		test.Fatalf("the command was written %q; asked for %q", commands["sink"].written.String(), asked)
	}
}

// a pipe is closed with what its command has not yet said left unread: a command that never
// stops writing is ended by that, and closing does not wait for it.
func TestClosingAPipeDoesNotWaitForWhatIsUnread(test *testing.T) {
	if runtime.GOOS == "windows" {
		test.Skip("the command that never stops writing is a Unix one")
	}
	state := newState(test)
	environment, err := state.NewEnvironment(lua.Base, IO(quietFiles()))
	if err != nil {
		test.Fatal(err)
	}
	finished := make(chan []string, 1)
	go func() {
		values, err := runIn(test, state, environment, `local pipe = io.popen("yes")
			local line = pipe:read("l")
			local closed, how = pipe:close()
			return line, closed, how`)
		if err != nil {
			test.Error(err)
		}
		finished <- described(state, values)
	}()
	select {
	case got := <-finished:
		// a shell that waits for the command, as that of Linux does, ends with a status of its
		// own for the signal that ended the command.
		if len(got) != 3 || got[0] != "y" || got[1] != "nil" || got[2] != "signal" && got[2] != "exit" {
			test.Fatalf("a pipe closed under a command that goes on writing: %q", got)
		}
	case <-time.After(30 * time.Second):
		test.Fatal("closing the pipe of a command that never stops writing did not return")
	}
}
