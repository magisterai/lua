package lua

import (
	"magisterai/lua/internal/bytecode"
	"magisterai/lua/internal/compiler"
)

// Program is an immutable compiled chunk, shareable across states.
// Its instruction format is internal and deliberately not a public API.
type Program struct{ code *bytecode.Program }

// Compile compiles the supported source subset. Unsupported syntax reports an error.
func Compile(name, source string) (*Program, error) {
	code, err := compiler.Compile(name, source)
	if err != nil {
		return nil, err
	}
	return &Program{code: code}, nil
}
