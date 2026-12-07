// Package library is Lua's string, table, math and utf8 libraries. Each is a lua.Library a host
// lists, whole or in part, when it makes an environment, so a script has exactly the libraries
// it should have.
//
// The functions here are host functions like an embedder's own: they are written with the
// exported interface of package lua and nothing else. The base and coroutine libraries are part
// of the runtime, because protected calls, errors, collection and coroutines are its machinery.
package library

import "github.com/magisterai/lua"

// spend charges the instruction budget for work on bytes bytes of text.
func spend(call lua.CallContext, bytes int) error {
	return call.Spend(uint64(bytes / lua.BytesPerInstruction))
}

// setFields stores a library's constants in its table.
func setFields(state *lua.State, library lua.Value, fields map[string]lua.Value) error {
	for name, value := range fields {
		key, err := state.String(name)
		if err != nil {
			return err
		}
		if err := state.Set(library, key, value); err != nil {
			return err
		}
	}
	return nil
}
