package lua

import "strings"

// Debug is the debug library, the table "debug". its functions read and change
// what a script is otherwise kept from: the variables of running functions, the upvalues of any
// function, and the metatable of any value. a host that does not trust a script leaves it out.
var Debug = Library{name: "debug", open: func(state *State, members, _ Value) error {
	return state.SetFunctions(members, map[string]HostFunction{
		"getinfo": debugGetInfo, "traceback": debugTraceback, "getlocal": debugGetLocal,
		"setlocal": debugSetLocal, "getupvalue": debugGetUpvalue, "setupvalue": debugSetUpvalue,
		"upvalueid": debugUpvalueID, "upvaluejoin": debugUpvalueJoin, "getmetatable": debugGetMetatable,
		"setmetatable": debugSetMetatable, "getregistry": debugGetRegistry,
		"getuservalue": debugGetUserValue, "setuservalue": debugSetUserValue,
		"sethook": debugSetHook, "gethook": debugGetHook,
	})
}}

// debugThread is the thread a debug function works on: its first argument when that is a
// coroutine, and the running thread otherwise. offset is where the other arguments begin.
func (call CallContext) debugThread() (thread *executionThread, offset int) {
	if coroutine := call.thread.coroutine(call.argument(0)); coroutine != nil {
		return coroutine.thread, 1
	}
	return call.thread, 0
}

const debugInfoOptions = "SlnrutLf"

func debugGetInfo(call CallContext) (int, error) {
	thread, offset := call.debugThread()
	options, err := call.OptionalString(offset+1, "flnSrtu")
	if err != nil {
		return 0, err
	}
	if strings.HasPrefix(options, ">") {
		return 0, call.ArgumentError(offset+1, "invalid option '>'")
	}
	function, index := call.argument(offset), -1
	if function.Kind() != FunctionKind {
		level, err := call.IntegerArgument(offset)
		if err != nil {
			return 0, err
		}
		var frame *callFrame
		if frame, index = thread.frameAt(level); frame == nil {
			return call.setResults(Nil())
		}
		function = frame.function
	}
	for _, option := range options {
		if !strings.ContainsRune(debugInfoOptions, option) {
			return 0, call.ArgumentError(offset+1, "invalid option")
		}
	}
	information, err := thread.functionInformation(function, index, options)
	if err != nil {
		return 0, err
	}
	return call.setResults(information)
}

// functionInformation builds the table getinfo returns for a function: the one running in the
// frame at index, or with index -1 a function that is not being called.
func (thread *executionThread) functionInformation(function Value, index int, options string) (Value, error) {
	state := thread.State
	information, err := state.NewTable(0)
	if err != nil {
		return Nil(), err
	}
	set := func(name string, value Value) {
		if err == nil {
			err = state.store(&state.tables.at(information.index()).value, state.intern(name), value)
		}
	}
	object := &state.functions.at(function.index()).value
	for _, option := range options {
		switch option {
		case 'S':
			source, short, first, last := state.functionSource(function)
			what := "C"
			if object.routine != nil {
				what = "Lua"
				if first == 0 {
					what = "main"
				}
			}
			set("source", state.intern(source))
			set("short_src", state.intern(short))
			set("linedefined", Integer(int64(first)))
			set("lastlinedefined", Integer(int64(last)))
			set("what", state.intern(what))
		case 'l':
			line := -1
			if index >= 0 {
				line = thread.frames[index].currentLine()
			}
			set("currentline", Integer(int64(line)))
		case 'u':
			parameters, variadic := 0, true
			if object.routine != nil {
				parameters, variadic = object.routine.Parameters, object.routine.Variadic
			}
			set("nups", Integer(int64(len(object.upvalues))))
			set("nparams", Integer(int64(parameters)))
			set("isvararg", Boolean(variadic))
		case 'n':
			if index >= 0 {
				if kind, name := thread.calledAs(index); kind != "" {
					set("name", state.intern(name))
					set("namewhat", state.intern(kind))
					continue
				}
			}
			set("namewhat", state.intern(""))
		case 'r':
			// values are in transfer only for the function a call or return hook is about.
			first, count := 0, 0
			if hook := &thread.hook; index >= 0 && index+2 == hook.frame {
				first, count = hook.transferFirst, hook.transferCount
			}
			set("ftransfer", Integer(int64(first)))
			set("ntransfer", Integer(int64(count)))
		case 't':
			set("istailcall", Boolean(index >= 0 && thread.frames[index].tail))
			extra := 0
			if index >= 0 {
				extra = int(thread.frames[index].extraArguments)
			}
			set("extraargs", Integer(int64(extra)))
		case 'L':
			if object.routine != nil {
				lines, failure := state.NewTable(0)
				if failure != nil {
					return Nil(), failure
				}
				for _, position := range object.routine.Positions {
					if err == nil {
						err = state.store(&state.tables.at(lines.index()).value, Integer(int64(position.Line)),
							Boolean(true))
					}
				}
				set("activelines", lines)
			}
		case 'f':
			set("func", function)
		}
	}
	return information, err
}

func debugTraceback(call CallContext) (int, error) {
	thread, offset := call.debugThread()
	message := call.argument(offset)
	switch message.Kind() {
	case NilKind, StringKind, IntegerKind, FloatKind:
	default:
		// a message that is not text is not a message this function can add to.
		return call.setResults(message)
	}
	first := int64(0)
	if thread == call.thread {
		first = 1
	}
	level, err := call.OptionalInteger(offset+1, first)
	if err != nil {
		return 0, err
	}
	var text []byte
	if message.Kind() != NilKind {
		described, _ := call.thread.stringOrNumber(message)
		text = append(append(text, described...), '\n')
	}
	return call.ReturnBytes(thread.traceback(text, level))
}

func debugGetMetatable(call CallContext) (int, error) {
	if err := call.RequireArgument(0); err != nil {
		return 0, err
	}
	return call.setResults(call.thread.metatable(call.argument(0)))
}

func debugSetMetatable(call CallContext) (int, error) {
	value, metatable := call.argument(0), call.argument(1)
	if call.argumentCount < 2 || metatable.Kind() != NilKind && metatable.Kind() != TableKind {
		return 0, call.ArgumentTypeError(1, "nil or table")
	}
	if err := call.thread.SetMetatable(value, metatable); err != nil {
		return 0, err
	}
	return call.setResults(value)
}

func debugGetRegistry(call CallContext) (int, error) {
	registry, err := call.thread.State.Registry()
	if err != nil {
		return 0, err
	}
	return call.setResults(registry)
}

// a full userdata has the user values its host made it with, numbered from one for a script.
func debugGetUserValue(call CallContext) (int, error) {
	number, err := call.OptionalInteger(1, 1)
	if err != nil {
		return 0, err
	}
	userdata := call.argument(0)
	if userdata.Kind() != UserdataKind {
		return call.setResults(Nil())
	}
	kept := call.thread.userdata.at(userdata.index()).value.userValues
	if number < 1 || number > int64(len(kept)) {
		return call.setResults(Nil())
	}
	return call.setResults(kept[number-1], Boolean(true))
}

func debugSetUserValue(call CallContext) (int, error) {
	userdata := call.argument(0)
	if userdata.Kind() != UserdataKind {
		return 0, call.ArgumentTypeError(0, "userdata")
	}
	if err := call.RequireArgument(1); err != nil {
		return 0, err
	}
	number, err := call.OptionalInteger(2, 1)
	if err != nil {
		return 0, err
	}
	index := int(min(max(number-1, -1), maximumUserValues))
	switch err := call.thread.SetUserValue(userdata, index, call.argument(1)); err {
	case nil:
		return call.setResults(userdata)
	case ErrNoUserValue:
		return call.setResults(Nil())
	default:
		return 0, err
	}
}
