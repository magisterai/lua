package library

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/magisterai/lua"
)

// a waitingCommand is a command that says nothing until it is stopped.
type waitingCommand struct {
	stopped chan struct{}
	once    sync.Once
}

func (command *waitingCommand) Read([]byte) (int, error) {
	<-command.stopped
	return 0, io.EOF
}

func (command *waitingCommand) Write(buffer []byte) (int, error) { return len(buffer), nil }
func (command *waitingCommand) Close() error                     { return nil }
func (command *waitingCommand) Wait() (Exit, error)              { return Exit{Code: 9, Signaled: true}, nil }

func (command *waitingCommand) Stop() error {
	command.once.Do(func() { close(command.stopped) })
	return nil
}

// functionsUnder compiles a script that returns functions, in an environment with the io and os
// libraries given and a function that ends the context it is handed.
func functionsUnder(test *testing.T, cancel context.CancelFunc, source string, libraries ...lua.Library) (*lua.State,
	[]lua.Value) {
	test.Helper()
	state := newState(test)
	if err := state.SetLimits(1<<60, 200); err != nil {
		test.Fatal(err)
	}
	host := lua.NewLibrary("", func(state *lua.State, members lua.Value) error {
		return state.SetFunctions(members, map[string]lua.HostFunction{
			"cancel": func(lua.CallContext) (int, error) { cancel(); return 0, nil },
		})
	})
	environment, err := state.NewEnvironment(append([]lua.Library{lua.Base, String, host}, libraries...)...)
	if err != nil {
		test.Fatal(err)
	}
	functions, err := runIn(test, state, environment, source)
	if err != nil {
		test.Fatal(err)
	}
	for _, function := range functions {
		kept, err := state.Retain(function)
		if err != nil {
			test.Fatal(err)
		}
		test.Cleanup(kept.Close)
	}
	return state, functions
}

// a script that waits for a command is not left waiting when the context of its call is done:
// the command is stopped. the script ends where it next runs.
func TestACommandIsStoppedWithTheContextOfTheCallThatWaits(test *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	command := &waitingCommand{stopped: make(chan struct{})}
	var executed context.Context
	files := Files{Run: func(string, bool) (Process, error) { return command, nil }}
	system := System{Execute: func(ctx context.Context, command string) (Exit, error) {
		executed = ctx
		<-ctx.Done()
		return Exit{Code: 9, Signaled: true}, nil
	}}
	state, functions := functionsUnder(test, cancel, `return function()
			local pipe = io.popen("waits")
			cancel()
			local text = pipe:read("a")
			while true do end
		end, function()
			os.execute("waits")
			while true do end
		end`, IO(files), OS(system))
	if _, err := state.CallWithContext(ctx, functions[0], nil, nil); !errors.Is(err, lua.ErrContextDone) {
		test.Fatalf("a script that waited for a command: %v", err)
	}
	select {
	case <-command.stopped:
	default:
		test.Fatal("the command a script was reading from was not stopped")
	}
	again, cancelAgain := context.WithCancel(context.Background())
	defer cancelAgain()
	go func() {
		time.Sleep(10 * time.Millisecond)
		cancelAgain()
	}()
	if _, err := state.CallWithContext(again, functions[1], nil, nil); !errors.Is(err, context.Canceled) {
		test.Fatalf("a script that waited in os.execute: %v", err)
	}
	if executed == nil || executed.Err() == nil {
		test.Fatal("os.execute was not given the context of its call")
	}
}

// a pipe a script keeps from one call to the next outlives the context of the call that opened
// it: a command is stopped only for a call that is waiting on it.
func TestAPipeOutlivesTheContextOfTheCallThatOpenedIt(test *testing.T) {
	stops := 0
	files := Files{Run: func(string, bool) (Process, error) {
		return &countedCommand{pipedCommand: pipedCommand{output: strings.NewReader("one\ntwo\n")}, stops: &stops}, nil
	}}
	state, functions := functionsUnder(test, func() {}, `local pipe
		return function() pipe = io.popen("list") return pipe:read("l") end,
			function() return pipe:read("l"), pipe:close() end`, IO(files))
	first, cancel := context.WithCancel(context.Background())
	values, err := state.CallWithContext(first, functions[0], nil, nil)
	cancel()
	if err != nil {
		test.Fatal(err)
	}
	expect(test, described(state, values), "one")
	second, cancel := context.WithCancel(context.Background())
	defer cancel()
	if values, err = state.CallWithContext(second, functions[1], nil, nil); err != nil {
		test.Fatal(err)
	}
	expect(test, described(state, values), "two", "true", "exit", "0")
	// what runs when a context is done runs on a goroutine of its own, so it is given a moment.
	time.Sleep(10 * time.Millisecond)
	if stops != 0 {
		test.Fatalf("a command no call was waiting on was stopped %d times", stops)
	}
}

type countedCommand struct {
	pipedCommand
	stops *int
}

func (command *countedCommand) Stop() error {
	*command.stops++
	return nil
}

// the machine's own shell: a command that sleeps is killed when the deadline passes. what the
// shell started is not, and lives on holding the pipe, so the second command is a short one: it
// is the read that must not wait for it.
func TestLocalCommandsAreKilledAtTheDeadline(test *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		test.Skip("no /bin/sh")
	}
	for name, source := range map[string]string{
		"os.execute": `return function() os.execute("exec sleep 20") while true do end end`,
		"io.popen": `return function()
				local text = io.popen("sleep 2; echo late"):read("a")
				while true do end
			end`,
		"a write": `return function()
				local pipe = io.popen("exec sleep 20", "w")
				pipe:write("x")
				pipe:close()
				while true do end
			end`,
	} {
		state, functions := functionsUnder(test, func() {}, source, IO(LocalFiles()), OS(LocalSystem()))
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		started := time.Now()
		_, err := state.CallWithContext(ctx, functions[0], nil, nil)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			test.Errorf("%s: %v", name, err)
		}
		if elapsed := time.Since(started); elapsed > time.Second {
			test.Errorf("%s returned %v after a deadline of 100ms", name, elapsed)
		}
	}
}
