package lua

import (
	"errors"
	"io/fs"
	"strings"

	"github.com/magisterai/lua/internal/bytecode"
)

// the reference's package.config: the directory separator, the separator of path templates, the
// mark a module's name replaces, and two marks that only its C loaders use.
const packageConfiguration = "/\n;\n?\n!\n-\n"

// the default paths are where require looks when a host or a script has not said: beside the
// program. the reference's own defaults begin with directories of the machine it was built for.
const (
	defaultPackagePath = "./?.lua;./?/init.lua"
	defaultBinaryPath  = "./?.so"
)

// there are no C modules to load, and the reference built without them says so in these words.
const noDynamicLibraries = "dynamic libraries not enabled; check your Lua installation"

// Package is the package library: the functions require, loadfile and dofile, and the table
// "package". A state reads no files, so read is how the host lets a file of Lua be found: it is
// given a name, for require each name that package.path makes of a module's, and returns the
// file's contents or an error when there is no such file. os.ReadFile is one, and so is a
// function over an embedded file system. With a nil read, require finds only what
// package.preload and package.loaded hold. loadfile and dofile read standard input when they are
// given no name, and ask read for it under the empty name.
//
// There are no C modules: a file found on package.cpath cannot be loaded, and package.loadlib
// reports that.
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
	fromBinaryPath, err := state.NewHostFunction(files.binarySearcher, library)
	if err != nil {
		return err
	}
	fromBinaryRoot, err := state.NewHostFunction(files.binaryRootSearcher, library)
	if err != nil {
		return err
	}
	loadFile, err := state.NewHostFunction(files.loadFile, library, environment)
	if err != nil {
		return err
	}
	doFile, err := state.NewHostFunction(files.doFile, library, environment)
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
	set(searchers, Integer(3), fromBinaryPath)
	set(searchers, Integer(4), fromBinaryRoot)
	for name, value := range map[string]Value{
		"path": state.intern(defaultPackagePath), "cpath": state.intern(defaultBinaryPath),
		"config": state.intern(packageConfiguration),
		"loaded": loaded, "preload": preload, "searchers": searchers,
	} {
		set(library, state.intern(name), value)
	}
	set(loaded, state.intern("_G"), environment)
	set(loaded, state.intern("package"), library)
	set(members, state.intern("package"), library)
	set(members, state.intern("require"), require)
	set(members, state.intern("loadfile"), loadFile)
	set(members, state.intern("dofile"), doFile)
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
	function, failure, err := call.loadFileContents(contents, "@"+filename, "bt", call.Captured(1))
	if err != nil {
		return 0, err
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

// loadFileContents makes a function of what a file holds, as the reference loads a file: a first
// line that begins with '#' is not Lua, and is skipped so that a script can name its interpreter.
func (call CallContext) loadFileContents(contents []byte, chunkName, mode string, environment Value) (Value, string,
	error) {
	if len(contents) > maximumLoadedSource {
		return Nil(), "chunk exceeds the source size limit", nil
	}
	source := strings.TrimPrefix(string(contents), "\xef\xbb\xbf")
	if strings.HasPrefix(source, "#") {
		_, rest, _ := strings.Cut(source, "\n")
		// the line's end stays, so that the lines after it keep their numbers, unless what
		// follows is a binary chunk, which begins where the line ends.
		if source = rest; !strings.HasPrefix(rest, bytecode.Signature[:1]) {
			source = "\n" + rest
		}
	}
	return call.loadChunk(source, chunkName, mode, environment)
}

// readFile is loadfile and dofile reading a file through the host, and saying what chunk name
// it has. with no name the file is standard input, as in the reference, which the host is asked
// for under the empty name. failure is the reference's message for a file that cannot be read.
func (files moduleFiles) readFile(name Value, filename string) (contents []byte, chunkName, failure string) {
	standardInput := name.Kind() == NilKind
	reason := "No such file or directory"
	if files.read != nil {
		contents, err := files.read(filename)
		if err == nil && standardInput {
			return contents, "=stdin", ""
		}
		if err == nil {
			return contents, "@" + filename, ""
		}
		if !errors.Is(err, fs.ErrNotExist) {
			reason = err.Error()
		}
	}
	if standardInput {
		return nil, "", "cannot read stdin"
	}
	return nil, "", "cannot open " + filename + ": " + reason
}

func (files moduleFiles) loadFile(call CallContext) (int, error) {
	filename, err := call.OptionalString(0, "")
	if err != nil {
		return 0, err
	}
	mode, err := call.OptionalString(1, "bt")
	if err != nil {
		return 0, err
	}
	if strings.Contains(mode, "B") {
		return 0, call.ArgumentError(1, "invalid mode")
	}
	environment := call.Captured(1)
	if call.argumentCount >= 3 {
		environment = call.Argument(2)
	}
	contents, chunkName, failure := files.readFile(call.Argument(0), filename)
	var function Value
	if failure == "" {
		if function, failure, err = call.loadFileContents(contents, chunkName, mode, environment); err != nil {
			return 0, err
		}
	}
	if failure != "" {
		text, err := call.thread.State.String(failure)
		if err != nil {
			return 0, err
		}
		return call.setResults(Nil(), text)
	}
	return call.setResults(function)
}

func (files moduleFiles) doFile(call CallContext) (int, error) {
	filename, err := call.OptionalString(0, "")
	if err != nil {
		return 0, err
	}
	contents, chunkName, failure := files.readFile(call.Argument(0), filename)
	var function Value
	if failure == "" {
		if function, failure, err = call.loadFileContents(contents, chunkName, "bt", call.Captured(1)); err != nil {
			return 0, err
		}
	}
	if failure != "" {
		// the message is the error value as it stands, with no position added.
		text, err := call.thread.State.String(failure)
		if err != nil {
			return 0, err
		}
		return 0, call.Raise(text)
	}
	return call.continueWith(function, 0, -1)
}

// binarySearcher looks along package.cpath as the reference does for a C module, so that a
// module that is not found is reported with the same list of names. one that is found cannot be
// loaded.
func (files moduleFiles) binarySearcher(call CallContext) (int, error) {
	name, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	return files.searchBinaryPath(call, name, name)
}

// binaryRootSearcher is the reference's last resort for a submodule: a C library named for the
// part of the name before its first dot.
func (files moduleFiles) binaryRootSearcher(call CallContext) (int, error) {
	name, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	root, _, nested := strings.Cut(name, ".")
	if !nested {
		return 0, nil
	}
	return files.searchBinaryPath(call, name, root)
}

func (files moduleFiles) searchBinaryPath(call CallContext, name, search string) (int, error) {
	path, err := call.index(call.Captured(0), call.thread.intern("cpath"))
	if err != nil {
		return 0, err
	}
	template, isText := call.thread.stringOrNumber(path)
	if !isText {
		return 0, call.RaiseString("'package.cpath' must be a string")
	}
	filename, _, missing := files.find(search, template, ".", "/")
	if filename == "" {
		return call.ReturnString(missing)
	}
	return 0, call.RaiseString("error loading module '" + name + "' from file '" + filename + "':\n\t" +
		noDynamicLibraries)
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

func packageLoadLibrary(call CallContext) (int, error) {
	if _, err := call.StringArgument(0); err != nil {
		return 0, err
	}
	if _, err := call.StringArgument(1); err != nil {
		return 0, err
	}
	thread := call.thread
	return call.setResults(Nil(), thread.intern(noDynamicLibraries), thread.intern("absent"))
}
