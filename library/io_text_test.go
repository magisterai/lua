package library

import (
	"strings"
	"testing"
)

// a flushCounter is a host's writer that keeps output of its own.
type flushCounter struct {
	written strings.Builder
	flushes int
}

func (counter *flushCounter) Write(content []byte) (int, error) {
	return counter.written.Write(content)
}
func (counter *flushCounter) Flush() error { counter.flushes++; return nil }

// a host that says its files are text files, as LocalFiles does on Windows, has a line end
// written as two bytes and read as one, wherever in the file it falls, and a file opened as
// binary left as it is.
func TestTextModeTurnsLineEndsBothWays(test *testing.T) {
	files := &memoryFiles{contents: map[string][]byte{
		"read":     []byte("x\r\ny\rz\r\n\x1ahidden"),
		"position": []byte("ab\r\ncd\r\nef"),
		"update":   []byte("ab\r\ncd\r\n"),
		// a line end that the reader's buffer splits in two.
		"split": []byte(strings.Repeat("a", bufferCapacity-1) + "\r\nb"),
	}}
	state := newState(test)
	got := run(test, state, `local written = io.open("written", "w")
		written:write("a\n", "b\r\n")
		written:close()
		local binary = io.open("binary", "wb")
		binary:write("a\n")
		binary:close()
		local lines = {}
		for line in io.lines("read") do lines[#lines + 1] = #line end
		local text, raw = io.open("read"):read("a"), io.open("read", "rb"):read("a")
		local positions = io.open("position")
		local first, after = positions:read("l"), positions:seek("cur")
		local next, then_at = positions:read(1), positions:seek("cur")
		local update = io.open("update", "r+")
		update:read("l")
		update:seek("cur", 0)
		update:write("X\n")
		update:close()
		local split = io.open("split")
		local head = split:read(`+"4096"+`)
		local at, tail = split:seek("cur"), split:read("a")
		return text, #raw, table.concat(lines, ","), first, after, next, then_at, #head, head:sub(-1) == "\n", at, tail`,
		IO(Files{Open: files.open, Text: true}))
	expect(test, got, "x\ny\rz\n", "15", "1,3", "ab", "4", "c", "5", "4096", "true", "4097", "b")
	for name, expected := range map[string]string{
		"written": "a\r\nb\r\r\n", "binary": "a\n", "update": "ab\r\nX\r\n\n",
	} {
		if actual := string(files.contents[name]); actual != expected {
			test.Errorf("the file %s holds %q, expected %q", name, actual, expected)
		}
	}
	// a host that does not say so has files that hold what is written.
	plain := &memoryFiles{contents: map[string][]byte{}}
	run(test, newState(test), `local file = io.open("plain", "w") file:write("a\n") file:close()`,
		IO(Files{Open: plain.open}))
	if actual := string(plain.contents["plain"]); actual != "a\n" {
		test.Errorf("a file that is not a text file holds %q", actual)
	}
}

// a script that flushes a file has a host's writer write out what it keeps, through text mode
// too.
func TestFlushReachesAWriterThatKeepsOutput(test *testing.T) {
	output, problems := &flushCounter{}, &flushCounter{}
	run(test, newState(test), `io.write("one\n")
		io.flush()
		io.stdout:write("two")
		io.stdout:flush()
		io.stderr:write("three")`, IO(Files{Output: textSink{output}, Error: problems}))
	if output.written.String() != "one\r\ntwo" || output.flushes != 2 || problems.flushes != 0 {
		test.Fatalf("%q written with %d flushes, and %d of the other file", output.written.String(), output.flushes,
			problems.flushes)
	}
}
