package lua

import (
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const referenceEncoder = `
local function encode(value)
  local kind=type(value)
  if kind=="number" then
    if math.type(value)=="integer" then return "integer:"..string.format("%d",value) end
    value=string.pack(">d",value)
    kind="float"
  end
  if kind=="string" or kind=="float" then
    return kind..":"..(value:gsub(".",function(character) return string.format("%02x",string.byte(character)) end))
  end
  return kind..":"..tostring(value)
end
local file=assert(io.open(arg[1],"rb"))
local subject=load(file:read("a"),"=conformance.lua")
file:close()
local values=subject and table.pack(pcall(subject)) or {false}
if not values[1] then io.write("error\n") else
  for index=2,values.n do io.write(encode(values[index]),"\n") end
end
`

func encodeResults(state *State, values []Value) string {
	var result strings.Builder
	for _, value := range values {
		switch value.Kind() {
		case NilKind:
			result.WriteString("nil:nil\n")
		case BooleanKind:
			fmt.Fprintf(&result, "boolean:%t\n", value.Truth())
		case IntegerKind:
			fmt.Fprintf(&result, "integer:%d\n", int64(value.payload))
		case FloatKind:
			fmt.Fprintf(&result, "float:%016x\n", value.payload)
		case StringKind:
			text, _ := state.Text(value)
			fmt.Fprintf(&result, "string:%s\n", hex.EncodeToString([]byte(text)))
		default:
			panic("differential cases must return scalar values")
		}
	}
	return result.String()
}

// The reference interpreter is optional and is never an ordinary test dependency.
func TestReferenceConformance(test *testing.T) {
	executable := referenceExecutable(test)
	examples := append([]sourceCase(nil), sourceCases...)
	for _, name := range []string{"Numeric", "Array", "Field", "LuaCall", "HostCall"} {
		arguments := "4096"
		setup := ""
		switch name {
		case "Array":
			setup = "local items={}; local i=1; while i<=4096 do items[i]=i; i=i+1 end; "
			arguments = "items,4096"
		case "Field":
			arguments = "{field=7},4096"
		case "HostCall":
			arguments = "4096,function(value) return value+1 end"
		}
		examples = append(examples, sourceCase{name: "workload " + name,
			source: "local function create() " + sourceWorkloads[name] +
				" end; local run=create(); " + setup + "return run(" + arguments + ")"})
	}
	for _, source := range []string{
		`return nil+1`, `local f=nil; return f()`, `local t={}; t[nil]=1`, `return 1//0`,
		`return "a\0b\255\x00"`, `return -0.0, 0x1p-100, 1e300, 0x10000000000000001`,
		`local function f(...) return ... end; return f(1,nil,3)`,
	} {
		examples = append(examples, sourceCase{name: source, source: source})
	}
	for _, example := range examples {
		test.Run(example.name, func(test *testing.T) {
			state := newTestState(test)
			_, function := compileTestSource(test, state, example.source)
			values, err := state.Call(function, nil, nil)
			actual := "error\n"
			if err == nil {
				actual = encodeResults(state, values)
			}
			requireReferenceOutput(test, executable, example.source, actual)
		})
	}
}

func TestReferenceFailedAssignments(test *testing.T) {
	executable := referenceExecutable(test)
	for _, assignment := range failedAssignments {
		test.Run(assignment, func(test *testing.T) {
			source := "local function create() " + assignmentFailureSource(assignment) +
				" end; local write,read=create(); local success=pcall(write); return success,read()"
			requireReferenceOutput(test, executable, source, "boolean:false\ninteger:23\n")
		})
	}
}

func referenceExecutable(test *testing.T) string {
	test.Helper()
	executable := os.Getenv("LUA_REFERENCE")
	if executable == "" {
		test.Skip("set LUA_REFERENCE to a C Lua 5.5 interpreter to run differential checks")
	}
	version, err := exec.Command(executable, "-v").CombinedOutput()
	if err != nil || !strings.HasPrefix(string(version), "Lua 5.5") {
		test.Fatalf("reference must be Lua 5.5: %s %v", version, err)
	}
	return executable
}

func referenceOutput(test *testing.T, executable, source string) string {
	test.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// the chunk is loaded under the name this runtime's tests compile it with, so that positions
	// in error messages agree.
	directory := test.TempDir()
	chunk, encoder := filepath.Join(directory, "chunk.lua"), filepath.Join(directory, "encoder.lua")
	if err := os.WriteFile(chunk, []byte(source), 0o600); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(encoder, []byte(referenceEncoder), 0o600); err != nil {
		test.Fatal(err)
	}
	output, err := exec.CommandContext(ctx, executable, "-E", encoder, chunk).CombinedOutput()
	if err != nil {
		// a chunk the reference refuses to compile is an error like any other.
		return "error\n"
	}
	return string(output)
}

func requireReferenceOutput(test *testing.T, executable, source, actual string) {
	test.Helper()
	if expected := referenceOutput(test, executable, source); actual != expected {
		test.Fatalf("%s\nGo or contract: %q\nC Lua: %q", source, actual, expected)
	}
}
