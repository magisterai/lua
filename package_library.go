package lua

import "strings"

// the reference's package.config: the directory separator, the separator of path templates, the
// mark a module's name replaces, and two marks that only its C loaders use.
const packageConfiguration = "/\n;\n?\n!\n-\n"

// defaultPackagePath is where require looks when a host or a script has not said: beside the
// program. the reference's own default begins with directories of the machine it was built for.
const defaultPackagePath = "./?.lua;./?/init.lua"

// Package is the package library: the function require and the table "package". A state reads
// no files, so read is how the host lets a module be found: it is given each name that
// package.path makes of a module's, and returns the file's contents or an error when there is no
// such file. os.ReadFile is one, and so is a function over an embedded file system. With a nil
// read, require finds only what package.preload and package.loaded hold.
//
// There are no C modules: package.cpath is empty and package.loadlib reports that.
func Package(read func(name string) ([]byte, error)) Library {
	files := moduleFiles{read: read}
	return Library{open: files.open, finish: recordLoadedLibraries}
}

type moduleFiles struct {
	read func(name string) ([]byte, error)
}

func (files moduleFiles) open(state *State, members, environment Value) error {
	tables := make([]Value, 4)
	for index := range tables {
		table, err := state.NewTable(0)
		if err != nil {
			return err
		}
		tables[index] = table
	}
	library, loaded, preload, searchers := tables[0], tables[1], tables[2], tables[3]
	if err := state.SetFunctions(library, map[string]HostFunction{
		"loadlib": packageLoadLibrary, "searchpath": files.searchPath,
	}); err != nil {
		return err
	}
	fromPreload, err := state.NewHostFunction(packagePreloaded, preload)
	if err != nil {
		return err
	}
	fromPath, err := state.NewHostFunction(files.searcher, library, environment)
	if err != nil {
		return err
	}
	require, err := state.NewHostFunction(packageRequire, library, loaded)
	if err != nil {
		return err
	}
	set := func(table Value, key Value, value Value) {
		if err == nil {
			err = state.Set(table, key, value)
		}
	}
	set(searchers, Integer(1), fromPreload)
	set(searchers, Integer(2), fromPath)
	for name, value := range map[string]Value{
		"path": state.intern(defaultPackagePath), "cpath": state.intern(""), "config": state.intern(packageConfiguration),
		"loaded": loaded, "preload": preload, "searchers": searchers,
	} {
		set(library, state.intern(name), value)
	}
	set(loaded, state.intern("_G"), environment)
	set(loaded, state.intern("package"), library)
	set(members, state.intern("package"), library)
	set(members, state.intern("require"), require)
	return err
}

// recordLoadedLibraries puts the libraries an environment was made with in package.loaded, where
// require finds them, as the reference's are.
func recordLoadedLibraries(state *State, environment Value, names []string) error {
	library, err := state.Get(environment, state.intern("package"))
	if err != nil || library.Kind() != TableKind {
		return err
	}
	loaded, err := state.Get(library, state.intern("loaded"))
	if err != nil || loaded.Kind() != TableKind {
		return err
	}
	for _, name := range names {
		key := state.intern(name)
		value, err := state.Get(environment, key)
		if err != nil {
			return err
		}
		if err := state.Set(loaded, key, value); err != nil {
			return err
		}
	}
	return nil
}

// packageRequire keeps the library's table and the table of loaded modules as captured values:
// a script that replaces package.loaded does not change where require looks, as in the reference.
func packageRequire(call CallContext) (int, error) {
	name, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	thread := call.thread
	library, loaded, key := call.Captured(0), call.Captured(1), call.Argument(0)
	if key.Kind() != StringKind {
		key = thread.intern(name)
	}
	if value, err := call.index(loaded, key); err != nil {
		return 0, err
	} else if value.Truth() {
		return call.setResults(value)
	}
	searchers, err := call.index(library, thread.intern("searchers"))
	if err != nil {
		return 0, err
	}
	if searchers.Kind() != TableKind {
		return 0, call.RaiseString("'package.searchers' must be a table")
	}
	var loader, data Value
	var missing []byte
	for position := int64(1); loader.Kind() != FunctionKind; position++ {
		searcher, err := thread.Get(searchers, Integer(position))
		if err != nil {
			return 0, err
		}
		if searcher.Kind() == NilKind {
			return 0, call.RaiseString("module '" + name + "' not found:" + string(missing))
		}
		var found [2]Value
		results, err := call.Call(searcher, []Value{key}, found[:0])
		if err != nil {
			return 0, err
		}
		for len(results) < 2 {
			results = append(results, Nil())
		}
		if results[0].Kind() == FunctionKind {
			loader, data = results[0], results[1]
		} else if text, described := thread.stringOrNumber(results[0]); described {
			missing = append(append(missing, "\n\t"...), text...)
		}
	}
	var produced [1]Value
	results, err := call.Call(loader, []Value{key, data}, produced[:0])
	if err != nil {
		return 0, err
	}
	if len(results) != 0 && results[0].Kind() != NilKind {
		if err := call.Assign(loaded, key, results[0]); err != nil {
			return 0, err
		}
	}
	value, err := call.index(loaded, key)
	if err != nil {
		return 0, err
	}
	if value.Kind() == NilKind {
		value = Boolean(true)
		if err := call.Assign(loaded, key, value); err != nil {
			return 0, err
		}
	}
	return call.setResults(value, data)
}

func packagePreloaded(call CallContext) (int, error) {
	name, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	loader, err := call.index(call.Captured(0), call.Argument(0))
	if err != nil {
		return 0, err
	}
	if loader.Kind() == NilKind {
		return call.ReturnString("no field package.preload['" + name + "']")
	}
	return call.setResults(loader, call.thread.intern(":preload:"))
}

// searcher looks for a module's file along package.path and compiles it.
func (files moduleFiles) searcher(call CallContext) (int, error) {
	name, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	thread := call.thread
	path, err := call.index(call.Captured(0), thread.intern("path"))
	if err != nil {
		return 0, err
	}
	template, isText := thread.stringOrNumber(path)
	if !isText {
		return 0, call.RaiseString("'package.path' must be a string")
	}
	filename, contents, missing := files.find(name, template, ".", "/")
	if filename == "" {
		return call.ReturnString(missing)
	}
	failure := "chunk exceeds the source size limit"
	var function Value
	if len(contents) <= maximumLoadedSource {
		if function, failure, err = call.loadChunk(string(contents), "@"+filename, "bt", call.Captured(1)); err != nil {
			return 0, err
		}
	}
	if failure != "" {
		return 0, call.RaiseString("error loading module '" + name + "' from file '" + filename + "':\n\t" + failure)
	}
	described, err := thread.State.String(filename)
	if err != nil {
		return 0, err
	}
	return call.setResults(function, described)
}

// find is the reference's search: every separator in the name becomes a directory separator, the
// name takes the place of each mark in the path, and the first of the resulting names that can
// be read is the file. missing lists the names tried, in the reference's words.
func (files moduleFiles) find(name, path, separator, directory string) (filename string, contents []byte,
	missing string) {
	if separator != "" {
		name = strings.ReplaceAll(name, separator, directory)
	}
	names := strings.ReplaceAll(path, "?", name)
	if files.read != nil && path != "" {
		for _, candidate := range strings.Split(names, ";") {
			if contents, err := files.read(candidate); err == nil {
				return candidate, contents, ""
			}
		}
	}
	return "", nil, "no file '" + strings.ReplaceAll(names, ";", "'\n\tno file '") + "'"
}

func (files moduleFiles) searchPath(call CallContext) (int, error) {
	name, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	path, err := call.StringArgument(1)
	if err != nil {
		return 0, err
	}
	separator, err := call.OptionalString(2, ".")
	if err != nil {
		return 0, err
	}
	directory, err := call.OptionalString(3, "/")
	if err != nil {
		return 0, err
	}
	filename, _, missing := files.find(name, path, separator, directory)
	text, err := call.thread.State.String(filename + missing)
	if err != nil {
		return 0, err
	}
	if filename == "" {
		return call.setResults(Nil(), text)
	}
	return call.setResults(text)
}

// there are no C modules to load, and the reference built without them says so in these words.
func packageLoadLibrary(call CallContext) (int, error) {
	if _, err := call.StringArgument(0); err != nil {
		return 0, err
	}
	if _, err := call.StringArgument(1); err != nil {
		return 0, err
	}
	thread := call.thread
	return call.setResults(Nil(), thread.intern("dynamic libraries not enabled; check your Lua installation"),
		thread.intern("absent"))
}
