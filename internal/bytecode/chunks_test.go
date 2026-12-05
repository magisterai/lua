package bytecode_test

import (
	"bytes"
	"reflect"
	"testing"

	"magisterai/lua/internal/bytecode"
	"magisterai/lua/internal/compiler"
)

const chunkSource = `local up = 1
local function outer(a, ...)
	local t <close> = setmetatable({}, {__close = function() end})
	for i = 1, 3 do up = up + i end
	local inner = function(x) return x + up, "text\0with zero", 1.5, -7, nil, true end
	return inner, {...}
end
return outer, function(...t) return t.n end`

// what is written is what is read: every field of every routine.
func TestChunksRoundTrip(test *testing.T) {
	program, err := compiler.Compile("chunk.lua", chunkSource, nil)
	if err != nil {
		test.Fatal(err)
	}
	program.ChunkName = "@chunk.lua"
	decoded, err := bytecode.Decode(program.Encode(false))
	if err != nil {
		test.Fatal(err)
	}
	if !bytes.Equal(decoded.Encode(false), program.Encode(false)) || decoded.ChunkName != program.ChunkName {
		test.Fatal("a chunk read back is written differently")
	}
	for index, routine := range decoded.Routines {
		original := program.Routines[index]
		if !reflect.DeepEqual(routine.Instructions, original.Instructions) ||
			!reflect.DeepEqual(routine.Constants, original.Constants) ||
			!reflect.DeepEqual(routine.Positions, original.Positions) || len(routine.Locals) != len(original.Locals) ||
			len(routine.Captures) != len(original.Captures) || routine.Source != original.Source ||
			routine.Registers != original.Registers || routine.Variadic != original.Variadic ||
			routine.NamedVarargs != original.NamedVarargs || routine.LastLineDefined != original.LastLineDefined {
			test.Fatalf("routine %d read back differs from the one written", index)
		}
	}
	stripped, err := bytecode.Decode(program.Encode(true))
	if err != nil {
		test.Fatal(err)
	}
	for index, routine := range stripped.Routines {
		original := program.Routines[index]
		if len(routine.Positions) != 0 || len(routine.Locals) != 0 || routine.Source != "?" ||
			!reflect.DeepEqual(routine.Instructions, original.Instructions) ||
			!reflect.DeepEqual(routine.Constants, original.Constants) || routine.LineDefined != original.LineDefined {
			test.Fatalf("stripped routine %d kept what it should not, or lost what it should keep", index)
		}
	}
}

// a function taken out of its program is a program whose routines are that function's alone.
func TestExtractRenumbersRoutines(test *testing.T) {
	program, err := compiler.Compile("chunk.lua", chunkSource, nil)
	if err != nil {
		test.Fatal(err)
	}
	for root := range program.Routines {
		extracted := program.Extract(root)
		if _, err := bytecode.NewProgram(extracted.Routines); err != nil {
			test.Fatalf("routine %d taken out is not a valid program: %v", root, err)
		}
		if extracted.Routines[0].LineDefined != program.Routines[root].LineDefined ||
			len(extracted.Routines) > len(program.Routines)-root {
			test.Fatalf("routine %d taken out has %d routines", root, len(extracted.Routines))
		}
	}
}

// a chunk cut anywhere is refused, and never read past its end.
func TestTruncatedChunksAreRefused(test *testing.T) {
	program, err := compiler.Compile("chunk.lua", chunkSource, nil)
	if err != nil {
		test.Fatal(err)
	}
	chunk := program.Encode(false)
	for length := range chunk {
		if _, err := bytecode.Decode(chunk[:length]); err == nil {
			test.Fatalf("a chunk cut to %d of %d bytes was read", length, len(chunk))
		}
	}
}
