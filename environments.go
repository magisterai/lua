package lua

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// the standard libraries fit in these local buffers. append grows them for larger host libraries.
const libraryBufferSize = 32

// Library is a set of named values a script can be given: one of Lua's standard libraries, or
// functions of the host's own. a script has the libraries its environment was made with and
// nothing else, so the list given to NewEnvironment is the whole of what it can reach.
type Library struct {
	name    string
	open    func(state *State, members, environment Value) error
	choices []choice
	// finish runs once the whole environment is made, with the names of the libraries that
	// went into it as tables.
	finish func(state *State, environment Value, names []string) error
}

// a choice narrows a library to the members named, or to all but them.
type choice struct {
	names []string
	keep  bool
}

// NewLibrary describes a library. open stores its members in the table it is given, which a
// script reads as the global called name. with an empty name the members are globals themselves,
// as the base library's are. open runs once for every environment the library goes into, so
// what it creates belongs to that environment alone.
func NewLibrary(name string, open func(state *State, members Value) error) Library {
	if open == nil {
		return Library{name: name}
	}
	return Library{name: name, open: func(state *State, members, _ Value) error { return open(state, members) }}
}

// Only returns the library with the members named and no others.
func (library Library) Only(names ...string) Library { return library.chosen(names, true) }

// Without returns the library with the members named left out.
func (library Library) Without(names ...string) Library { return library.chosen(names, false) }

func (library Library) chosen(names []string, keep bool) Library {
	library.choices = append(slices.Clip(library.choices), choice{slices.Clone(names), keep})
	return library
}

// NewEnvironment returns a table of globals holding the libraries listed, in the order listed:
// where two supply the same global, the later one is the one a script sees. a chunk loaded with
// the table reaches what is in it and what the host stores in it afterwards. each environment has
// library tables and functions of its own, so what a script changes in one, another does not see.
// the table is borrowed as any object is: a program loaded with it keeps it alive, and a host
// that holds it between calls otherwise retains it.
//
// a name given to Only or Without that the library does not have is an error: a misspelt name
// would otherwise leave a script holding what the host meant to withhold.
func (state *State) NewEnvironment(libraries ...Library) (Value, error) {
	environment, err := state.NewTable(0)
	if err != nil {
		return Nil(), err
	}
	// only a library with a finish step needs the list of names for package.loaded.
	var names []string
	for index := range libraries {
		if libraries[index].finish != nil {
			names = make([]string, 0, len(libraries))
			break
		}
	}
	for _, library := range libraries {
		if err := state.openLibrary(library, environment); err != nil {
			return Nil(), err
		}
		if names != nil && library.name != "" {
			names = append(names, library.name)
		}
	}
	for _, library := range libraries {
		if library.finish != nil {
			if err := library.finish(state, environment, names); err != nil {
				return Nil(), err
			}
		}
	}
	return environment, nil
}

func (state *State) openLibrary(library Library, environment Value) error {
	if library.open == nil {
		return errors.New("library has nothing to open")
	}
	members, err := state.NewTable(0)
	if err != nil {
		return err
	}
	if err := library.open(state, members, environment); err != nil {
		return err
	}
	for _, choice := range library.choices {
		if err := state.choose(library, members, choice); err != nil {
			return err
		}
	}
	if library.name != "" {
		if err := state.Set(environment, state.intern(library.name), members); err != nil {
			return err
		}
		return state.nameMembers(members, library.name+".")
	}
	names, err := state.memberNames(members)
	if err != nil {
		return err
	}
	for _, name := range names {
		key := state.intern(name)
		value, err := state.Get(members, key)
		if err != nil {
			return err
		}
		switch value.Kind() {
		case FunctionKind:
			state.nameFunction(value, name)
		case TableKind:
			// a table among a library's globals is a library within it, as package is.
			if err := state.nameMembers(value, name+"."); err != nil {
				return err
			}
		}
		if err := state.Set(environment, key, value); err != nil {
			return err
		}
	}
	return nil
}

func (state *State) nameMembers(table Value, prefix string) error {
	object, err := state.table(table)
	if err != nil {
		return err
	}
	// string keys live in the hash part. no callback or collection runs during this scan.
	type member struct {
		name     string
		function Value
	}
	var local [libraryBufferSize]member
	members := local[:0]
	for _, entry := range object.entries.slots {
		if entry.key.Kind() != StringKind || entry.value.Kind() != FunctionKind {
			continue
		}
		name, err := state.Text(entry.key)
		if err != nil {
			return err
		}
		members = append(members, member{name, entry.value})
	}
	// for a function with aliases the last name in alphabetical order wins.
	slices.SortFunc(members, func(left, right member) int { return strings.Compare(left.name, right.name) })
	for _, member := range members {
		state.nameFunction(member.function, prefix+member.name)
	}
	return nil
}

// memberNames lists a library's members in name order, so that a state is built the same way
// every time.
func (state *State) memberNames(members Value) ([]string, error) {
	var names []string
	key, _, found, err := state.Next(members, Nil())
	for ; found && err == nil; key, _, found, err = state.Next(members, key) {
		if key.Kind() == StringKind {
			names = append(names, state.strings.at(key.index()).value.text)
		}
	}
	slices.Sort(names)
	return names, err
}

func (state *State) choose(library Library, members Value, choice choice) error {
	for _, name := range choice.names {
		value, err := state.Get(members, state.intern(name))
		if err != nil {
			return err
		}
		if value.Kind() != NilKind {
			continue
		}
		if library.name == "" {
			return fmt.Errorf("no global %q in the library it is chosen from", name)
		}
		return fmt.Errorf("no %q in the %s library", name, library.name)
	}
	removed := choice.names
	if choice.keep {
		names, err := state.memberNames(members)
		if err != nil {
			return err
		}
		removed = slices.DeleteFunc(names, func(name string) bool { return slices.Contains(choice.names, name) })
	}
	for _, name := range removed {
		if err := state.Set(members, state.intern(name), Nil()); err != nil {
			return err
		}
	}
	return nil
}

// SetFunctions stores host functions in a table under their names, as a library's open does.
func (state *State) SetFunctions(table Value, functions map[string]HostFunction) error {
	if _, err := state.table(table); err != nil {
		return err
	}
	var local [libraryBufferSize]string
	names := slices.Grow(local[:0], len(functions))
	for name := range functions {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		function, err := state.NewHostFunction(functions[name])
		if err != nil {
			return err
		}
		if err := state.Set(table, state.intern(name), function); err != nil {
			return err
		}
	}
	return nil
}

// nameFunction records what a library function is called where it was installed, for an error
// about it when host code called it and no instruction names it.
func (state *State) nameFunction(function Value, name string) {
	if state.libraries.functionNames == nil {
		state.libraries.functionNames = make(map[Value]string)
	}
	state.libraries.functionNames[function] = name
}

// forgetCollectedNames drops the names of functions that are gone. it looks only when enough
// host functions have been collected that half the names could be theirs, so a state that keeps
// its environments never does, and one that drops them pays for each name once.
func (state *State) forgetCollectedNames() {
	libraries := &state.libraries
	if 2*libraries.collectedHostFunctions < len(libraries.functionNames) {
		return
	}
	libraries.collectedHostFunctions = 0
	for function := range libraries.functionNames {
		if state.functions.find(function) == nil {
			delete(libraries.functionNames, function)
		}
	}
}
