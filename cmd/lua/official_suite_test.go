package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// officialMainStruck are the tests struck from main.lua, the file of C Lua's test suite that
// tests its interpreter, each with the decision behind it. struck, they let the rest run.
var officialMainStruck = map[string]string{
	"there are no C modules": `RUN("env LUA_CPATH='./libs/?.so' lua -l lib2-v2 -e 'print(lib2.id())' > %s",
    out)
checkout("true\n")`,
	"a chunk loads only where it was dumped": `prepfile("#comment\n" .. string.dump(load("print(3)")), true)
RUN('lua %s > %s', prog, out)
checkout('3\n')`,
}

// main.lua runs the interpreter it is run by some seventy times, from a shell: every option,
// the environment variables, the prompt, warnings, the ways a program ends and an interrupt
// from the keyboard. it passes here as it passes under C Lua.
func TestTheReferencesTestsOfItsInterpreter(test *testing.T) {
	if runtime.GOOS == "windows" {
		test.Skip("the file needs a Unix shell")
	}
	directory := "../../refrences/lua-c/testes"
	if chosen := os.Getenv("LUA_TESTS"); chosen != "" {
		directory = chosen
	}
	content, err := os.ReadFile(filepath.Join(directory, "main.lua"))
	if err != nil {
		test.Skipf("C Lua's test suite is not at %s; set LUA_TESTS", directory)
	}
	source := string(content)
	for reason, struck := range officialMainStruck {
		if strings.Count(source, struck) != 1 {
			test.Fatalf("main.lua no longer has the one test that is struck from it because %s", reason)
		}
		// the lines stay, as comments, so that every other line keeps its number.
		source = strings.Replace(source, struck, "-- "+strings.ReplaceAll(struck, "\n", "\n-- "), 1)
	}
	working := test.TempDir()
	if err := os.WriteFile(filepath.Join(working, "main.lua"), []byte(source), 0o644); err != nil {
		test.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, commandPath, "main.lua")
	command.Dir = working
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "TMPDIR=" + test.TempDir()}
	var output bytes.Buffer
	command.Stdout, command.Stderr = &output, &output
	if err := command.Run(); err != nil || !strings.HasSuffix(output.String(), "\nOK\n") {
		test.Fatalf("%v\n%s", err, output.String())
	}
}
