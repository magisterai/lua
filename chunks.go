package lua

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"sync"

	"github.com/magisterai/lua/internal/bytecode"
)

// a binary chunk is a function written out by Dump, which is what string.dump returns, for load
// to read back. the reference warns that a crafted chunk can crash it. here a chunk carries a
// seal only this process can make, and one without it is refused: a script can dump and load
// its own functions, and cannot write instructions the compiler did not.
var chunkSeal struct {
	once sync.Once
	key  [sha256.Size]byte
}

func sealOf(chunk []byte) []byte {
	chunkSeal.once.Do(func() {
		if _, err := rand.Read(chunkSeal.key[:]); err != nil {
			panic("no randomness to seal binary chunks with: " + err.Error())
		}
	})
	seal := hmac.New(sha256.New, chunkSeal.key[:])
	seal.Write(chunk)
	return seal.Sum(nil)
}

var errUndumpable = errors.New("unable to dump given function")

// Dump writes a Lua function as a binary chunk: its instructions and those of the functions it
// creates, without the values of its upvalues. Stripped, the chunk has no names, positions or
// source, and errors in the function say so. A host function cannot be dumped.
//
// Only the process that dumped a chunk loads it: Undump and load refuse any other bytes.
func (state *State) Dump(function Value, strip bool) ([]byte, error) {
	slot := resolveSlot(state, &state.functions, function, FunctionKind)
	if slot == nil {
		return nil, state.objectError(function, ErrFunctionExpected)
	}
	object := &slot.value
	if object.routine == nil {
		return nil, errUndumpable
	}
	root := 0
	for index := range object.code.routines {
		if &object.code.routines[index] == object.routine {
			root = index
		}
	}
	chunk := object.code.program.Extract(root).Encode(strip)
	return append(chunk, sealOf(chunk)...), nil
}

// Undump reads a binary chunk that Dump wrote in this process. Loaded, the program's function
// has new upvalues: the first is the environment it is loaded with, and the others are nil.
func Undump(chunk []byte) (*Program, error) {
	body := len(chunk) - sha256.Size
	if body < 0 || !hmac.Equal(chunk[body:], sealOf(chunk[:body])) {
		// a chunk cut short and one made elsewhere look the same from here.
		return nil, errors.New("bad binary format (truncated chunk, or not one this process dumped)")
	}
	code, err := bytecode.Decode(chunk[:body])
	if err != nil {
		return nil, err
	}
	return &Program{code: code}, nil
}
