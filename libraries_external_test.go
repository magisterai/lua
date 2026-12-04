package lua_test

import (
	"magisterai/lua"
	"magisterai/lua/library"
)

func init() {
	lua.StandardLibraries = []lua.Library{library.String, library.Math, library.Table, library.UTF8}
}
