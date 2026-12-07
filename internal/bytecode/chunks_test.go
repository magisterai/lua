package bytecode_test

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/magisterai/lua/internal/bytecode"
	"github.com/magisterai/lua/internal/compiler"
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

// the room a table is made with is read as it was written, and never as more.
func TestTableRoomRoundTrip(test *testing.T) {
	for _, sizes := range [][4]int{
		{0, 0, 0, 0}, {3, 0, 3, 0}, {0, 2, 0, 2}, {4, 5, 4, 5}, {255, 127, 255, 127}, {255, 400, 255, 127},
		{256, 3, 256, 0}, {32767, 0, 32767, 0}, {70000, 0, 32767, 0}, {70000, 9, 32767, 0},
	} {
		listItems, keys := bytecode.TableRoom(int(bytecode.EncodeTableRoom(sizes[0], sizes[1])))
		if listItems != sizes[2] || keys != sizes[3] {
			test.Errorf("room for %d items and %d keys is read as %d and %d", sizes[0], sizes[1], listItems, keys)
		}
	}
}

// a string that several routines name is written once, and read back in each.
func TestAChunkWritesEachStringOnce(test *testing.T) {
	program, err := compiler.Compile("chunk.lua", `local function first() return sharedglobal.sharedfield end
		local function second() return sharedglobal, "sharedfield", "" end
		return first, second, sharedglobal`, nil)
	if err != nil {
		test.Fatal(err)
	}
	program.ChunkName = "@chunk.lua"
	encoded := program.Encode(false)
	for _, text := range []string{"sharedglobal", "sharedfield", "_ENV", "@chunk.lua"} {
		if count := bytes.Count(encoded, []byte(text)); count != 1 {
			test.Errorf("%s is written %d times", text, count)
		}
	}
	decoded, err := bytecode.Decode(encoded)
	if err != nil {
		test.Fatal(err)
	}
	for index, routine := range decoded.Routines {
		if !reflect.DeepEqual(routine.Constants, program.Routines[index].Constants) ||
			!reflect.DeepEqual(routine.Captures, program.Routines[index].Captures) {
			test.Fatalf("routine %d read back differs from the one written", index)
		}
	}
	// a place among the strings that was never written is refused.
	first := bytes.Index(encoded, []byte("@chunk.lua")) - 1
	if _, err := bytecode.Decode(append(encoded[:first:first], 0, 9)); err == nil {
		test.Fatal("a chunk that refers to a string it does not hold was read")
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
