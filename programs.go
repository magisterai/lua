package lua

import (
	"github.com/magisterai/lua/internal/bytecode"
	"github.com/magisterai/lua/internal/compiler"
)

// Program is an immutable compiled chunk, shareable across states.
// Its instruction format is internal and deliberately not a public API.
type Program struct{ code *bytecode.Program }

// Compile compiles a chunk of Lua 5.5 source. name is the chunk name its error messages carry. A syntax
// error is a SourceError. A host bounds the source it compiles by what it expects of it: Compile
// refuses only a source larger than a string may be, MaximumStringBytes.
func Compile(name, source string) (*Program, error) {
	return compileChunk(name, "@"+name, source)
}

// compileChunk compiles source under the name its messages show, and keeps the chunk name that
// name was made from for a debugger to report.
func compileChunk(display, chunkName, source string) (*Program, error) {
	code, err := compiler.Compile(display, source, foldArithmetic)
	if err != nil {
		return nil, err
	}
	code.ChunkName = chunkName
	return &Program{code: code}, nil
}

// Listing describes the compiled instructions for a person debugging a chunk. Its form is not
// stable and nothing reads it back.
func (program *Program) Listing() string { return program.code.Listing() }
