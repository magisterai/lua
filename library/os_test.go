package library

import (
	"context"
	"errors"
	"io/fs"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/magisterai/lua"
)

func TestTheSystemIsTheHosts(test *testing.T) {
	var removed, renamed, executed []string
	var exits []int
	system := System{
		Now:      func() time.Time { return time.Unix(1_000_000_000, 0) },
		Location: time.FixedZone("EAST", 3*3600),
		Clock:    func() float64 { return 1.5 },
		Environment: func(name string) (string, bool) {
			value, found := map[string]string{"HOME": "/home/script", "EMPTY": ""}[name]
			return value, found
		},
		Remove: func(name string) error {
			removed = append(removed, name)
			return fs.ErrNotExist
		},
		Rename: func(from, to string) error {
			renamed = append(renamed, from+">"+to)
			return nil
		},
		TemporaryName: func() (string, error) { return "/scratch/name", nil },
		Execute: func(ctx context.Context, command string) (Exit, error) {
			executed = append(executed, command)
			return Exit{Code: 2}, nil
		},
		Exit: func(code int) { exits = append(exits, code) },
	}
	state := newState(test)
	got := run(test, state, `os.exit(); os.exit(true); os.exit(false); os.exit(7)
		local removed, why, number = os.remove("gone")
		return os.time(), os.date("%Y-%m-%d %H:%M:%S %z %Z"), os.date("!%H"), os.date("*t").hour, os.clock(),
			os.getenv("HOME"), os.getenv("EMPTY"), os.getenv("PATH"), removed, why, number, os.rename("a", "b"),
			os.tmpname(), os.execute(), select(3, os.execute("a command")), os.time({year = 2001, month = 9, day = 9, hour = 4,
			min = 46, sec = 40})`, OS(system))
	expect(test, got, "1000000000", "2001-09-09 04:46:40 +0300 EAST", "01", "4", "1.5", "/home/script", "", "nil", "nil",
		"gone: No such file or directory", "2", "true", "/scratch/name", "true", "2", "1000000000")
	if strings.Join(removed, " ") != "gone" || strings.Join(renamed, " ") != "a>b" ||
		strings.Join(executed, " ") != "a command" || len(exits) != 4 || exits[0] != 0 || exits[1] != 0 ||
		exits[2] != 1 || exits[3] != 7 {
		test.Fatalf("removed %q, renamed %q, executed %q, exits %v", removed, renamed, executed, exits)
	}
}

// a host that gives the library nothing leaves a script the arithmetic of dates, in UTC, and
// nothing of the machine: no clock, no environment, no files, no commands, and no way out.
func TestAWithheldSystemIsRefused(test *testing.T) {
	state := newState(test)
	got := run(test, state, `local function message(...) return (select(2, pcall(...))) end
		return message(os.time), message(os.date), message(os.clock), os.getenv("HOME"), message(os.remove, "x"),
			message(os.rename, "x", "y"), message(os.tmpname), os.execute(), message(os.execute, "ls"), message(os.exit),
			os.time({year = 2001, month = 9, day = 9, hour = 1, min = 46, sec = 40}), os.date("%H:%M %Z", 1000000000),
			os.difftime(5, 2), os.setlocale()`, OS(System{}))
	expect(test, got, "'time' not supported", "'date' not supported", "'clock' not supported", "nil",
		"'remove' not supported", "'rename' not supported", "unable to generate a unique filename", "false",
		"'execute' not supported", "'exit' not supported", "1000000000", "01:46 UTC", "3.0", "C")
}

// os.exit writes what the files of the io library still hold before the host ends the program,
// as the exit of a C program does for the reference.
func TestExitWritesWhatFilesHold(test *testing.T) {
	files := &memoryFiles{contents: map[string][]byte{}}
	var atExit string
	system := System{Exit: func(int) { atExit = string(files.contents["log"]) }}
	state := newState(test)
	run(test, state, `local log = io.open("log", "w")
		log:write("the last line")
		os.exit(0)`, IO(Files{Open: files.open}), OS(system))
	if atExit != "the last line" {
		test.Fatalf("at exit the file held %q", atExit)
	}
}

// os.exit closes the state first when its second argument asks: the variables to be closed,
// then every finalizer, the files among them, and only then does the host end the program.
func TestExitClosesTheStateWhenAsked(test *testing.T) {
	files := &memoryFiles{contents: map[string][]byte{}}
	var exits []int
	var atExit string
	system := System{Exit: func(code int) { exits, atExit = append(exits, code), string(files.contents["log"]) }}
	state := newState(test)
	environment, err := state.NewEnvironment(lua.Base, IO(Files{Open: files.open}), OS(system))
	if err != nil {
		test.Fatal(err)
	}
	_, err = runIn(test, state, environment, `local log = io.open("log", "w")
		setmetatable({}, {__gc = function() log:write("finalized.") end})
		local held <close> = setmetatable({}, {__close = function(_, problem)
			log:write("closed ", tostring(problem), ".")
		end})
		pcall(os.exit, 3, true)
		log:write("not reached.")`)
	if !errors.Is(err, lua.ErrClosedState) || len(exits) != 1 || exits[0] != 3 || atExit != "closed nil.finalized." {
		test.Fatalf("exits %v with the file holding %q: %v", exits, atExit, err)
	}
}

func TestLocalSystemAndFiles(test *testing.T) {
	directory := test.TempDir()
	state := newState(test)
	environment, err := state.NewEnvironment(lua.Base, String, IO(quietFiles()), OS(stayingSystem()))
	if err != nil {
		test.Fatal(err)
	}
	name, err := state.String(directory)
	if err != nil {
		test.Fatal(err)
	}
	setField(test, state, environment, "directory", name)
	values, err := runIn(test, state, environment, `local name = directory .. "/made.txt"
		local file = assert(io.open(name, "w"))
		file:write("on the disk")
		file:close()
		assert(os.rename(name, name .. ".moved"))
		local moved = io.open(name .. ".moved")
		local text = moved:read("a")
		moved:close()
		local temporary = os.tmpname()
		local made = io.open(temporary)
		local exists = made ~= nil
		if made then made:close() end
		return text, os.remove(name .. ".moved"), io.open(name .. ".moved"), exists, os.remove(temporary),
			os.time() > 1700000000, os.clock() < 60, os.getenv("PATH") ~= nil,
			(io.popen("echo piped"):read("l"):gsub("\r", ""))`)
	if err != nil {
		test.Fatal(err)
	}
	expect(test, described(state, values), "on the disk", "true", "nil", "true", "true", "true", "true", "true", "piped")
}

// the clock of the local system counts the work of the process and not its waiting, as C's does.
// neither half supposes the machine is idle: work is done until the clock has moved, however
// long that takes on a machine that is busy, and waiting is tried more than once, since the
// collector may run in the background of any one wait.
func TestTheLocalClockCountsWorkAndNotWaiting(test *testing.T) {
	if runtime.GOOS == "windows" {
		test.Skip("the clock is time passed on windows")
	}
	clock := LocalSystem().Clock
	before, started, total := clock(), time.Now(), 0
	for clock()-before < 0.05 {
		for step := 0; step < 100_000; step++ {
			total += step
		}
		if time.Since(started) > 30*time.Second {
			test.Fatalf("the clock went on %.3f s in %v of work", clock()-before, time.Since(started))
		}
	}
	var waits []float64
	for attempt := 0; attempt < 5; attempt++ {
		before = clock()
		time.Sleep(200 * time.Millisecond)
		waits = append(waits, clock()-before)
		if waits[attempt] < 0.1 {
			return
		}
	}
	test.Errorf("the clock went on %.3f s in each of five waits of 0.2 s, having counted to %d", waits, total)
}
