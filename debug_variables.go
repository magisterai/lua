package lua

import (
	"slices"
	"weak"

	"github.com/magisterai/lua/internal/bytecode"
)

// hiddenVarargTable says the debug library lists a variable for this function's vararg table,
// after the parameters, that has no register: the reference gives every function with varargs
// one, and here an unnamed one needs none.
func (routine *loadedRoutine) hiddenVarargTable() bool {
	return routine.Variadic && routine.LineDefined != 0 && !routine.NamedVarargs
}

// variableNumber is the number localVariable knows a register by when no named variable is in
// the way.
func (routine *loadedRoutine) variableNumber(register int) int {
	if routine.hiddenVarargTable() && register >= routine.Parameters {
		return register + 2
	}
	return register + 1
}

// localVariable finds the variable of a frame that the debug library numbers: the locals in
// scope where the frame is, in the order declared, then whatever else its registers hold, as
// "(temporary)". a negative number is a vararg. slot is where the value is on the stack, or -1
// for a variable that has a name and no storage.
func (thread *executionThread) localVariable(index int, number int64) (name string, slot int, found bool) {
	frame := &thread.frames[index]
	routine := frame.routine
	if routine == nil {
		if number < 1 || number > int64(frame.top) {
			return "", 0, false
		}
		return "(C temporary)", frame.base + int(number) - 1, true
	}
	if number < 0 {
		// a function that packs its varargs into a table keeps them there and nowhere else.
		packs := len(routine.Instructions) != 0 && routine.Instructions[0].Operation() == bytecode.PackVarargs
		if packs || -number > int64(frame.variableCount) {
			return "", 0, false
		}
		return "(vararg)", frame.base - int(frame.variableCount) + int(-number) - 1, true
	}
	if routine.hiddenVarargTable() {
		// the variable for the vararg table is listed without a value.
		switch after := int64(routine.Parameters) + 1; {
		case number == after:
			return "(vararg table)", -1, true
		case number > after:
			number--
		}
	}
	position := max(frame.instruction-1, 0)
	var active []bytecode.LocalVariable
	for _, local := range routine.Locals {
		if int(local.Start) <= position && position < int(local.End) {
			active = append(active, local)
		}
	}
	if number >= 1 && number <= int64(len(active)) {
		// the order declared: a later variable comes into scope no earlier, and variables that
		// come into scope together are recorded in the order they were declared.
		slices.SortStableFunc(active, func(left, right bytecode.LocalVariable) int {
			return int(left.Start) - int(right.Start)
		})
		local := active[number-1]
		return local.Name, frame.base + int(local.Register), true
	}
	// the registers in use end where the function it called begins, or at the top of the stack.
	limit := frame.base + routine.Registers
	if index == len(thread.frames)-1 {
		limit = min(limit, thread.stackTop)
	} else if next := thread.frames[index+1].returnBase; next >= frame.base &&
		(next < limit || index+2 == thread.hook.frame) {
		// a hook function is called above everything the function has in use, which may be
		// more results than it has registers.
		limit = next
	}
	if number < 1 || int64(frame.base)+number-1 >= int64(limit) {
		return "", 0, false
	}
	return "(temporary)", frame.base + int(number) - 1, true
}

func debugGetLocal(call CallContext) (int, error) {
	thread, offset := call.debugThread()
	number, err := call.IntegerArgument(offset + 1)
	if err != nil {
		return 0, err
	}
	if function := call.argument(offset); function.Kind() == FunctionKind {
		// a function that is not running has only the names of its parameters.
		routine := thread.functions.at(function.index()).value.routine
		if routine != nil && number >= 1 && number <= int64(routine.Parameters) {
			for _, local := range routine.Locals {
				if local.Start == 0 && int64(local.Register) == number-1 {
					return call.setResults(thread.intern(local.Name))
				}
			}
		}
		return call.setResults(Nil())
	}
	level, err := call.IntegerArgument(offset)
	if err != nil {
		return 0, err
	}
	_, index := thread.frameAt(level)
	if index < 0 {
		return 0, call.ArgumentError(offset, "level out of range")
	}
	name, slot, found := thread.localVariable(index, number)
	if !found {
		return call.setResults(Nil())
	}
	value := Nil()
	if slot >= 0 {
		value = thread.stack[slot]
	}
	return call.setResults(call.thread.intern(name), value)
}

func debugSetLocal(call CallContext) (int, error) {
	thread, offset := call.debugThread()
	level, err := call.IntegerArgument(offset)
	if err != nil {
		return 0, err
	}
	number, err := call.IntegerArgument(offset + 1)
	if err != nil {
		return 0, err
	}
	_, index := thread.frameAt(level)
	if index < 0 {
		return 0, call.ArgumentError(offset, "level out of range")
	}
	if err := call.RequireArgument(offset + 2); err != nil {
		return 0, err
	}
	name, slot, found := thread.localVariable(index, number)
	if !found {
		return call.setResults(Nil())
	}
	if slot >= 0 {
		thread.stack[slot] = call.argument(offset + 2)
	}
	return call.setResults(call.thread.intern(name))
}

// upvalueArgument reads a function and the number of one of its upvalues, checked in the
// reference's order: the number first. cell is nil when the function has no such upvalue.
func (call CallContext) upvalueArgument(index int) (object *functionObject, cell **upvalue, name string, err error) {
	number, err := call.IntegerArgument(index + 1)
	if err != nil {
		return nil, nil, "", err
	}
	function := call.argument(index)
	if function.Kind() != FunctionKind {
		return nil, nil, "", call.ArgumentTypeError(index, "function")
	}
	object = &call.thread.functions.at(function.index()).value
	if number < 1 || number > int64(len(object.upvalues)) {
		return object, nil, "", nil
	}
	if object.routine != nil {
		if name = object.routine.Captures[number-1].Name; name == "" {
			name = "(no name)"
		}
	}
	return object, &object.upvalues[number-1], name, nil
}

func debugGetUpvalue(call CallContext) (int, error) {
	_, cell, name, err := call.upvalueArgument(0)
	if err != nil || cell == nil {
		return 0, err
	}
	return call.setResults(call.thread.intern(name), capturedValue(*cell))
}

func debugSetUpvalue(call CallContext) (int, error) {
	if err := call.RequireArgument(2); err != nil {
		return 0, err
	}
	_, cell, name, err := call.upvalueArgument(0)
	if err != nil || cell == nil {
		return 0, err
	}
	thread, value := call.thread, call.argument(2)
	if capture := *cell; capture.thread != nil {
		capture.thread.stack[capture.stackIndex()] = value
	} else {
		capture.value = value
		if thread.marking {
			thread.barrier(value)
		}
	}
	return call.setResults(thread.intern(name))
}

// upvalueIdentities numbers the upvalues a program has asked the identity of. two closures that
// share a variable hold one cell, so the cell is what is numbered. the numbers are kept beside
// the cells and not in them, weakly, so that asking keeps no variable alive.
type upvalueIdentities struct {
	numbers map[weak.Pointer[upvalue]]int64
	next    int64
	// sweepAt is the size at which numbers of cells that are gone are next looked for.
	sweepAt int
}

func (identities *upvalueIdentities) of(cell *upvalue) int64 {
	key := weak.Make(cell)
	if number, known := identities.numbers[key]; known {
		return number
	}
	if identities.numbers == nil {
		identities.numbers, identities.sweepAt = make(map[weak.Pointer[upvalue]]int64), 64
	}
	if len(identities.numbers) >= identities.sweepAt {
		identities.sweep()
	}
	identities.next++
	identities.numbers[key] = identities.next
	return identities.next
}

// sweep forgets the numbers of cells that are gone, and puts off the next look until there are
// twice as many as are left.
func (identities *upvalueIdentities) sweep() {
	for known := range identities.numbers {
		if known.Value() == nil {
			delete(identities.numbers, known)
		}
	}
	identities.sweepAt = max(64, 2*len(identities.numbers))
}

func debugUpvalueID(call CallContext) (int, error) {
	_, cell, _, err := call.upvalueArgument(0)
	if err != nil {
		return 0, err
	}
	if cell == nil {
		return call.setResults(Nil())
	}
	return call.setResults(LightUserdata(uint64(call.thread.libraries.upvalues.of(*cell))))
}

func debugUpvalueJoin(call CallContext) (int, error) {
	first, target, _, err := call.upvalueArgument(0)
	if err != nil {
		return 0, err
	}
	if target == nil {
		return 0, call.ArgumentError(1, "invalid upvalue index")
	}
	second, source, _, err := call.upvalueArgument(2)
	if err != nil {
		return 0, err
	}
	if source == nil {
		return 0, call.ArgumentError(3, "invalid upvalue index")
	}
	if first.routine == nil {
		return 0, call.ArgumentError(0, "Lua function expected")
	}
	if second.routine == nil {
		return 0, call.ArgumentError(2, "Lua function expected")
	}
	*target = *source
	if thread := call.thread; thread.marking {
		// the first function may have been traversed already, and now reaches this value.
		thread.barrier(capturedValue(*source))
	}
	return 0, nil
}
