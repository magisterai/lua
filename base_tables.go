package lua

func baseSetMetatable(call CallContext) (int, error) {
	table, metatable := call.Argument(0), call.Argument(1)
	if err := call.requireTable(0); err != nil {
		return 0, err
	}
	if call.argumentCount < 2 || metatable.Kind() != NilKind && metatable.Kind() != TableKind {
		return 0, call.ArgumentError(1, "nil or table expected, got "+call.argumentTypeName(1))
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
	if err := call.RequireArgument(0); err != nil {
		return 0, err
	}
	value := call.Argument(0)
	if protected := call.thread.handler(value, eventMetatable); protected.Kind() != NilKind {
		return call.setResults(protected)
	}
	return call.setResults(call.thread.metatable(value))
}

func baseRawGet(call CallContext) (int, error) {
	if err := call.requireTable(0); err != nil {
		return 0, err
	}
	if err := call.RequireArgument(1); err != nil {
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
	if err := call.requireTable(0); err != nil {
		return 0, err
	}
	if err := call.RequireArgument(2); err != nil {
		return 0, err
	}
	if err := call.thread.Set(table, call.Argument(1), call.Argument(2)); err != nil {
		return 0, err
	}
	return call.setResults(table)
}

func baseRawEqual(call CallContext) (int, error) {
	if err := call.RequireArgument(1); err != nil {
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
		return 0, call.ArgumentError(0, "table or string expected, got "+call.argumentTypeName(0))
	}
}
