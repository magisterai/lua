package compiler

import (
	"github.com/magisterai/lua/internal/bytecode"
	"github.com/magisterai/lua/internal/syntax"
)

func (compiler *functionCompiler) requireAssignable(name *syntax.Name, binding variableBinding) {
	if binding.constant {
		compiler.fail(name.Position(), "attempt to assign to const variable '"+name.Text+"'")
	}
}

// loopBody compiles a for body whose variables occupy consecutive registers from first.
// the first variable is the control variable, which lua 5.5 makes read-only.
func (compiler *functionCompiler) loopBody(names []string, first int, body []syntax.Statement, at syntax.Position) {
	firstLocal := len(compiler.locals)
	for index, name := range names {
		compiler.declare(localBinding{name: name, register: first + index, constant: index == 0})
	}
	compiler.next = first + len(names)
	compiler.body(body)
	compiler.endScope(firstLocal, first, bodyEnd(body, at))
}

// a numeric loop evaluates its start, limit, and step into three registers. the prepare
// instruction rewrites them as count or limit, step, and control variable; because that variable
// is read-only it is also the loop index, and one instruction advances each iteration.
func (compiler *functionCompiler) numericFor(statement *syntax.NumericFor) {
	at := statement.Position()
	saved := compiler.next
	state := compiler.reserve(3, at)
	compiler.next = state
	compiler.expression(statement.Start, compiler.reserve(1, at), 1)
	compiler.expression(statement.Limit, compiler.reserve(1, at), 1)
	if statement.Step != nil {
		compiler.expression(statement.Step, compiler.reserve(1, at), 1)
	} else {
		compiler.constant(compiler.reserve(1, at), bytecode.Integer(1), placed(at, statement.Limit.LastToken()))
	}
	compiler.next = state + 2
	loop := compiler.beginLoop()
	// the hidden variables come into scope before the loop's own, which a debugger lists after.
	firstLocal := len(compiler.locals)
	compiler.declareLoopState(state, 2)
	// the loop is prepared when its do has been read, and counted on the line of its for.
	prepared := at
	if statement.Do.Line != 0 {
		prepared = placed(at, statement.Do)
	}
	prepare := compiler.emit(bytecode.EncodeBranch(bytecode.NumericForPrepare, uint8(state), 0), prepared)
	start := len(compiler.routine.Instructions)
	compiler.loopBody([]string{statement.Variable}, state+2, statement.Body, at)
	back := compiler.emit(bytecode.EncodeBranch(bytecode.NumericForLoop, uint8(state), 0), at)
	compiler.patch(back, start)
	compiler.patch(prepare, len(compiler.routine.Instructions))
	compiler.endLoop(loop)
	compiler.release(firstLocal)
	compiler.next = saved
}

// a generic loop keeps its iterator and state in two hidden registers below its variables.
// the first variable is the control value: the call instruction passes it to the iterator
// and the results land on the variables themselves.
func (compiler *functionCompiler) genericFor(statement *syntax.GenericFor) {
	at := statement.Position()
	saved, firstLocal := compiler.next, len(compiler.locals)
	// the expression list may supply a fourth value, which is closed when the loop ends. it is
	// kept below the loop's other registers and acts as a hidden to-be-closed variable.
	values := statement.Values
	closer := -1
	if len(values) > 3 || multipleResults(values[len(values)-1]) {
		closer = compiler.reserve(1, at)
	}
	state := compiler.reserve(3, at)
	// the hidden variables are declared in the reference's order, which is the order a debugger
	// lists them in: the iterator, its state, and then the value to close.
	// what is done once the expressions are read is on the line of the last of them, and the
	// loop is entered when its do has been read: the reference's instruction for entering marks
	// the value to close, so marking it is on that line too.
	read := placed(at, values[len(values)-1].LastToken())
	entered := at
	if statement.Do.Line != 0 {
		entered = placed(at, statement.Do)
	}
	if closer >= 0 {
		compiler.values(values, state, 4, read)
		compiler.move(closer, state+3, entered)
		compiler.declareLoopState(state, 2)
		compiler.markClose(closer, "(for state)", entered)
		compiler.declare(localBinding{name: "(for state)", register: closer, closing: true})
	} else {
		compiler.values(values, state, 3, read)
		compiler.declareLoopState(state, 2)
	}
	compiler.next = state + 2
	compiler.ensure(state+2+max(len(statement.Names), 3), at)
	loop := compiler.beginLoop()
	if closer >= 0 {
		// a break closes the loop's value where it stands, and goes past the loop's end.
		loop.first = closer
	}
	entry := compiler.emit(bytecode.EncodeJump(0), entered)
	start := len(compiler.routine.Instructions)
	compiler.loopBody(statement.Names, state+2, statement.Body, at)
	compiler.patch(entry, len(compiler.routine.Instructions))
	// the call of the iterator is on the line its expressions begin on, as in the reference,
	// which is where an iterator that cannot be called is reported.
	calling := values[0].Position()
	compiler.operation(bytecode.GenericForCall, state, len(statement.Names), 0, calling)
	back := compiler.emit(bytecode.EncodeBranch(bytecode.GenericForLoop, uint8(state), 0), calling)
	compiler.patch(back, start)
	// a loop that ends of itself arrives here, where its end has been read. the reference closes
	// the loop's fourth value there whether or not there is one, so a hook is given the line of
	// the end: a loop with no such value has an instruction there all the same. a break has
	// closed what there is to close and goes past it, as in the reference.
	if closer >= 0 {
		compiler.operation(bytecode.CloseScope, closer, 0, 0, placed(at, statement.LastToken()))
	} else {
		compiler.operation(bytecode.CloseUpvalues, state, 0, 0, placed(at, statement.LastToken()))
	}
	compiler.endLoop(loop)
	compiler.release(firstLocal)
	compiler.next = saved
}

// declareLoopState names the hidden registers of a loop as C Lua names its own, for a debugger
// that lists the variables of a function.
func (compiler *functionCompiler) declareLoopState(first, count int) {
	for register := first; register < first+count; register++ {
		compiler.declare(localBinding{name: "(for state)", register: register})
	}
}
