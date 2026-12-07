package lua

import "github.com/magisterai/lua/internal/bytecode"

// arithmetic on strings belongs to the string library, as in C Lua: a string that spells a
// number is an operand only because the metatable every string shares holds these functions.
// a program can replace or remove them, and a state without the library has no such arithmetic.
var stringArithmeticEvents = [...]struct {
	event     metaEvent
	operation bytecode.Operation
}{
	{eventAdd, bytecode.Add}, {eventSubtract, bytecode.Subtract}, {eventMultiply, bytecode.Multiply},
	{eventModulo, bytecode.Modulo}, {eventPower, bytecode.Power}, {eventDivide, bytecode.Divide},
	{eventFloorDivide, bytecode.FloorDivide}, {eventNegate, bytecode.Negate},
}

// SetStringMethods makes a table the place where a method called on a string is found, so that
// with the string library's table s:upper() works, and installs arithmetic on strings that
// spell numbers. Opening the string library does this.
func (state *State) SetStringMethods(methods Value) error {
	if _, err := state.table(methods); err != nil {
		return err
	}
	if state.sharedMetatables[StringKind].Kind() == NilKind {
		metatable, err := state.NewTable(0)
		if err != nil {
			return err
		}
		state.sharedMetatables[StringKind] = metatable
	}
	state.internEvents()
	metatable := &state.tables.at(state.sharedMetatables[StringKind].index()).value
	if err := state.installStringArithmetic(metatable); err != nil {
		return err
	}
	return state.store(metatable, state.events[eventIndex], methods)
}

func (state *State) installStringArithmetic(metatable *tableObject) error {
	for _, entry := range stringArithmeticEvents {
		function, err := state.NewHostFunction(stringArithmetic(entry.event, entry.operation))
		if err != nil {
			return err
		}
		if err := state.store(metatable, state.events[entry.event], function); err != nil {
			return err
		}
		state.libraries.stringArithmetic[entry.event] = function
	}
	return nil
}

// builtinArithmetic reports whether a handler is the string library's own for the event. the
// interpreter then does the function's work in place, which nothing can tell from calling it.
func (state *State) builtinArithmetic(handler Value, event metaEvent) bool {
	return handler == state.libraries.stringArithmetic[event] && handler.Kind() != NilKind
}

// otherHandler is where the library's function turns when its operands are not both numbers:
// to the second operand's metamethod, unless that operand is a string too.
func (state *State) otherHandler(right Value, event metaEvent) Value {
	if right.Kind() == StringKind {
		return Nil()
	}
	return state.handler(right, event)
}

func stringArithmeticError(event metaEvent, left, right Value) error {
	return &runtimeError{
		message: "attempt to " + eventNames[event][2:] + " a '" + left.TypeName() + "' with a '" +
			right.TypeName() + "'",
		cause: ErrNumberExpected,
	}
}

func stringArithmetic(event metaEvent, operation bytecode.Operation) HostFunction {
	return func(call CallContext) (int, error) {
		thread := call.thread
		left, right := call.Argument(0), call.Argument(1)
		first, spelled := thread.coerced(left)
		if spelled && call.argumentCount < 2 {
			// the reference leaves the converted operand where the second would be.
			right = first
		}
		if second, alsoSpelled := thread.coerced(right); spelled && alsoSpelled {
			var result Value
			var err error
			if operation == bytecode.Negate {
				result, err = negateValue(first)
			} else {
				result, err = binaryArithmetic(operation, first, second)
			}
			if err != nil {
				return 0, err
			}
			return call.setResults(result)
		}
		handler := thread.otherHandler(right, event)
		if handler.Kind() == NilKind {
			return 0, stringArithmeticError(event, left, right)
		}
		arguments, destination := [2]Value{left, right}, [1]Value{}
		results, err := call.Call(handler, arguments[:], destination[:0])
		if err != nil {
			return 0, err
		}
		if len(results) == 0 {
			return call.setResults(Nil())
		}
		return call.setResults(results[0])
	}
}
