package main

import (
	"strings"

	"github.com/magisterai/lua"
)

// versionSuffix ends the name of a variable that is meant for this version of Lua alone.
const versionSuffix = "_5_5"

// the paths require searches when no variable says, which are the reference's on a system that
// is not Windows, so that the modules installed for C Lua 5.5 are found.
const (
	defaultPath = "/usr/local/share/lua/5.5/?.lua;/usr/local/share/lua/5.5/?/init.lua;" +
		"/usr/local/lib/lua/5.5/?.lua;/usr/local/lib/lua/5.5/?/init.lua;./?.lua;./?/init.lua"
	defaultBinaryPath = "/usr/local/lib/lua/5.5/?.so;/usr/local/lib/lua/5.5/loadall.so;./?.so"
)

// createArgumentTable makes the global arg, which holds every argument of the command line:
// the script's name at 0, its arguments after it, and what came before at negative indices.
// without a script the program's name is at 0.
func (session *session) createArgumentTable() error {
	state, script := session.state, max(session.options.script, 0)
	table, err := state.NewTableWithCapacity(len(session.arguments)-script-1, script+1)
	if err != nil {
		return err
	}
	for index, argument := range session.arguments {
		text, err := state.String(argument)
		if err != nil {
			return err
		}
		if err := state.Set(table, lua.Integer(int64(index-script)), text); err != nil {
			return err
		}
	}
	key, err := state.String("arg")
	if err != nil {
		return err
	}
	return session.call.Assign(session.globals, key, table)
}

// setPaths gives package.path and package.cpath the values of LUA_PATH and LUA_CPATH, in which
// ";;" stands for the default.
func (session *session) setPaths(globals lua.Value) error {
	packages, err := session.field(globals, "package")
	if err != nil || packages.Kind() != lua.TableKind {
		return err
	}
	for _, path := range []struct{ field, variable, fallback string }{
		{"path", "LUA_PATH", defaultPath}, {"cpath", "LUA_CPATH", defaultBinaryPath},
	} {
		text, err := session.state.String(session.searchPath(path.variable, path.fallback))
		if err != nil {
			return err
		}
		if err := session.setField(packages, path.field, text); err != nil {
			return err
		}
	}
	return nil
}

func (session *session) searchPath(variable, fallback string) string {
	path, set := session.variable(variable + versionSuffix)
	if !set {
		if path, set = session.variable(variable); !set {
			return fallback
		}
	}
	before, after, marked := strings.Cut(path, ";;")
	if !marked {
		return path
	}
	if before != "" {
		before += ";"
	}
	if after != "" {
		after = ";" + after
	}
	return before + fallback + after
}
