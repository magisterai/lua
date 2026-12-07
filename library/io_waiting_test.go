package library

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/magisterai/lua"
)

// a slowInput is a standard input that gives a line when the test sends one, and waits until
// then, as a terminal does. nothing can tell it to stop waiting.
type slowInput struct{ lines chan string }

func (input slowInput) Read(buffer []byte) (int, error) {
	line, open := <-input.lines
	if !open {
		return 0, io.EOF
	}
	return copy(buffer, line), nil
}

// callWithin runs a function under a deadline and fails the test if the call outlives it by
// much: a script that still waits for its file would never return.
func callWithin(test *testing.T, state *lua.State, function lua.Value, wait time.Duration) error {
	test.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, err := state.CallWithContext(ctx, function, nil, nil)
		finished <- err
	}()
	select {
	case err := <-finished:
		return err
	case <-time.After(30 * time.Second):
		test.Fatal("the call did not end with its context: the script is still waiting for its file")
		return nil
	}
}

// a script that waits for standard input stops waiting when the context of its call is done,
// and what the input gives afterwards is not lost: the next call reads it.
func TestAScriptDoesNotWaitForStandardInputPastItsContext(test *testing.T) {
	input := slowInput{lines: make(chan string, 1)}
	state, functions := functionsUnder(test, func() {}, `return function()
			local line = io.read()
			while true do end
		end, function() return io.read(), io.read() end`, IO(Files{Input: input}))
	if err := callWithin(test, state, functions[0], 20*time.Millisecond); !errors.Is(err, lua.ErrContextDone) {
		test.Fatalf("a script that waited for standard input: %v", err)
	}
	input.lines <- "came late\nand more\n"
	results, err := state.Call(functions[1], nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	expect(test, described(state, results), "came late", "and more")
}

// a file that can be told when to stop waiting, here a pipe, is told when the context of the
// call that reads it is done, and waits again for the next call.
func TestAScriptDoesNotWaitForAPipePastItsContext(test *testing.T) {
	if runtime.GOOS == "windows" {
		test.Skip("a pipe cannot be told when to stop waiting on Windows")
	}
	reading, writing, err := os.Pipe()
	if err != nil {
		test.Fatal(err)
	}
	defer writing.Close()
	files := Files{Open: func(string, int) (File, error) { return reading, nil }}
	state, functions := functionsUnder(test, func() {}, `local pipe = io.open("the pipe")
		return function()
			local line = pipe:read("l")
			while true do end
		end, function() return pipe:read("l") end`, IO(files))
	if err := callWithin(test, state, functions[0], 20*time.Millisecond); !errors.Is(err, lua.ErrContextDone) {
		test.Fatalf("a script that waited for a pipe: %v", err)
	}
	if _, err := writing.WriteString("came late\n"); err != nil {
		test.Fatal(err)
	}
	results, err := state.Call(functions[1], nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	expect(test, described(state, results), "came late")
}

// a host that gives its own buffered reader for standard input shares it with the script: each
// reads on from where the other stopped.
func TestABufferedInputIsSharedWithTheHost(test *testing.T) {
	shared := bufio.NewReaderSize(strings.NewReader("first\nsecond\nthird\n"), 16)
	state, functions := functionsUnder(test, func() {}, `return function() return io.read() end`,
		IO(Files{Input: shared}))
	var lines []string
	for range 2 {
		results, err := state.Call(functions[0], nil, nil)
		if err != nil {
			test.Fatal(err)
		}
		lines = append(lines, described(state, results)...)
		line, _ := shared.ReadString('\n')
		lines = append(lines, strings.TrimSuffix(line, "\n"))
	}
	expect(test, lines, "first", "second", "third", "")
}
