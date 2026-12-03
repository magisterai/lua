package lua

func baseSetMetatable(call CallContext) (int, error) {
	table, metatable := call.Argument(0), call.Argument(1)
	if err := call.requireTable(0, "setmetatable"); err != nil {
		return 0, err
	}
	if call.argumentCount < 2 || metatable.Kind() != NilKind && metatable.Kind() != TableKind {
		return 0, argumentError(2, "setmetatable", "nil or table expected, got "+suppliedType(call, 1))
	}
	if call.thread.handler(table, eventMetatable).Kind() != NilKind {
		return 0, ErrProtectedMetatable
	}
	if err := call.thread.SetMetatable(table, metatable); err != nil {
		return 0, err
	}
	return call.setResults(table)
}

func baseGetMetatable(call CallContext) (int, error) {
	if err := call.requireValue(0, "getmetatable"); err != nil {
		return 0, err
	}
	value := call.Argument(0)
	if protected := call.thread.handler(value, eventMetatable); protected.Kind() != NilKind {
		return call.setResults(protected)
	}
	return call.setResults(call.thread.metatable(value))
}

func baseRawGet(call CallContext) (int, error) {
	if err := call.requireTable(0, "rawget"); err != nil {
		return 0, err
	}
	if err := call.requireValue(1, "rawget"); err != nil {
		return 0, err
	}
	value, err := call.thread.Get(call.Argument(0), call.Argument(1))
	if err != nil {
		return 0, err
	}
	return call.setResults(value)
}

func baseRawSet(call CallContext) (int, error) {
	table := call.Argument(0)
	if err := call.requireTable(0, "rawset"); err != nil {
		return 0, err
	}
	if err := call.requireValue(2, "rawset"); err != nil {
		return 0, err
	}
	if err := call.thread.Set(table, call.Argument(1), call.Argument(2)); err != nil {
		return 0, err
	}
	return call.setResults(table)
}

func baseRawEqual(call CallContext) (int, error) {
	if err := call.requireValue(1, "rawequal"); err != nil {
		return 0, err
	}
	return call.setResults(Boolean(call.Argument(0).Equal(call.Argument(1))))
}

func baseRawLength(call CallContext) (int, error) {
	value := call.Argument(0)
	switch value.Kind() {
	case TableKind:
		return call.setResults(Integer(call.thread.tables.at(value.index()).value.length()))
	case StringKind:
		return call.setResults(Integer(int64(len(call.thread.strings.at(value.index()).value.text))))
	default:
		return 0, argumentError(1, "rawlen", "table or string expected, got "+suppliedType(call, 0))
	}
}

// index reads through __index from a host function. a function handler runs by synchronous
// reentry, so it cannot yield and counts against the host call depth.
func (call CallContext) index(container, key Value) (Value, error) {
	thread := call.thread
	for range maximumHandlerChain {
		handler := thread.handler(container, eventIndex)
		if container.Kind() == TableKind {
			value, err := thread.rawGet(container, key)
			if err != nil || value.Kind() != NilKind || handler.Kind() == NilKind {
				return value, err
			}
		} else if handler.Kind() == NilKind {
			return Nil(), ErrTableExpected
		}
		if handler.Kind() == FunctionKind {
			arguments, destination := [2]Value{container, key}, [1]Value{}
			results, err := call.Call(handler, arguments[:], destination[:0])
			if err != nil || len(results) == 0 {
				return Nil(), err
			}
			return results[0], nil
		}
		container = handler
	}
	return Nil(), ErrHandlerChain
}
