package lua_test

import (
	"magisterai/lua"
	"magisterai/lua/library"
)

func init() {
	lua.StandardLibraries = []func(*lua.State, lua.Value) error{
		library.OpenString, library.OpenMath, library.OpenTable, library.OpenUTF8,
	}
}
