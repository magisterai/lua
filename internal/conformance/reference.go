package conformance

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// referenceEncoder is the program the reference runs a chunk with. It writes each result on a
// line of its own, in the form Results writes: the two must agree.
const referenceEncoder = `
local function encode(value)
  local kind=type(value)
  if kind=="number" then
    if math.type(value)=="integer" then return "integer:"..string.format("%d",value) end
    if value~=value then return "float:nan" end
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

// ChunkName is the name a chunk is loaded under on both sides, so that the positions in error
// messages agree.
const ChunkName = "conformance.lua"

// Failure is the result of a chunk that does not compile or raises an error.
const Failure = "error\n"

// Results writes a chunk's results in the form the reference's encoder writes them. A chunk
// returns scalars only: a table or a function has no form the two sides could share.
type Results struct{ text strings.Builder }

func (results *Results) Nil()                { results.text.WriteString("nil:nil\n") }
func (results *Results) Boolean(value bool)  { fmt.Fprintf(&results.text, "boolean:%t\n", value) }
func (results *Results) Integer(value int64) { fmt.Fprintf(&results.text, "integer:%d\n", value) }
func (results *Results) Text() string        { return results.text.String() }

// String writes the bytes in hexadecimal: a string may hold any byte.
func (results *Results) String(value string) {
	fmt.Fprintf(&results.text, "string:%s\n", hex.EncodeToString([]byte(value)))
}

// Float writes the eight bytes of the number, so that every bit of a result is compared. A
// number that is not one is written as that alone: its sign and the rest of its bits are the
// processor's and the C compiler's, and C Lua itself gives 0.0 // 0.0 a different sign on
// different machines.
func (results *Results) Float(value float64) {
	if math.IsNaN(value) {
		results.text.WriteString("float:nan\n")
		return
	}
	fmt.Fprintf(&results.text, "float:%016x\n", math.Float64bits(value))
}

// ReferenceExecutable is the interpreter LUA_REFERENCE names. The reference is optional and never
// an ordinary test dependency: without it the test is skipped.
func ReferenceExecutable(test *testing.T) string {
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

// referenceTimeout is how long the reference is given for one chunk. the slowest chunk takes
// it a second on an idle machine, and a machine that is busy with many tests several times
// that: the limit is there for a reference that hangs, not to time it.
const referenceTimeout = 2 * time.Minute

// ReferenceOutput is what the reference returns for a chunk, encoded as Results encodes. A
// reference that could not be run to its end has given no answer, and the test fails saying
// why: only an interpreter that ran the chunk and reported failure has answered with an error.
func ReferenceOutput(test *testing.T, executable, source string) string {
	test.Helper()
	output, err := referenceAnswer(executable, source, test.TempDir(), referenceTimeout)
	if err != nil {
		test.Fatalf("%v:\n%s", err, source)
	}
	return output
}

// referenceAnswer runs the reference on a chunk in a directory it may write to. Its answer is
// what it printed, or Failure when it ran the chunk and said the chunk failed, which is also
// what it says of a chunk it refuses to compile. An error is a reference that gave no answer:
// one that could not be started, did not finish in time, or was stopped by a signal.
func referenceAnswer(executable, source, directory string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	chunk, encoder := filepath.Join(directory, "chunk.lua"), filepath.Join(directory, "encoder.lua")
	if err := os.WriteFile(chunk, []byte(source), 0o600); err != nil {
		return "", err
	}
	if err := os.WriteFile(encoder, []byte(referenceEncoder), 0o600); err != nil {
		return "", err
	}
	started := time.Now()
	output, err := exec.CommandContext(ctx, executable, "-E", encoder, chunk).CombinedOutput()
	if err == nil {
		return string(output), nil
	}
	var exited *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return "", fmt.Errorf("the reference did not finish within %v, so its answer is not known", timeout)
	case !errors.As(err, &exited):
		return "", fmt.Errorf("the reference could not be run: %w", err)
	case !exited.Exited():
		return "", fmt.Errorf("the reference was stopped after %v (%v) having printed %q, so its answer is not known",
			time.Since(started).Round(time.Millisecond), exited, output)
	}
	return Failure, nil
}

// RequireReferenceOutput fails the test unless the reference returns actual for the chunk.
func RequireReferenceOutput(test *testing.T, executable, source, actual string) {
	test.Helper()
	if expected := ReferenceOutput(test, executable, source); actual != expected {
		test.Fatalf("%s\nGo or contract: %q\nC Lua: %q", source, actual, expected)
	}
}
