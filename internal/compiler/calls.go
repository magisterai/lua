package compiler

import (
	"strconv"

	"github.com/magisterai/lua/internal/bytecode"
	"github.com/magisterai/lua/internal/syntax"
)

// call compiles a call. the function is asked for when it has been read, and a method when its
// name has been. an argument is asked for when the comma after it has been read, and the last
// when the token that ends the arguments has been. the call itself is put on the line of the
// token the arguments begin with.
func (compiler *functionCompiler) call(call *syntax.Call, destination, wanted int, tail bool) {
	at := call.Position()
	argumentCount := len(call.Arguments)
	if call.Receiver != nil {
		argumentCount++
	}
	compiler.ensure(destination+max(1+argumentCount, wanted), at)
	firstArgument := destination + 1
	if call.Receiver != nil {
		method := call.Function.(*syntax.Index).Key
		named := placed(at, method.Position())
		compiler.expressionAt(call.Receiver, firstArgument, 1, named)
		if key, constant := compiler.smallConstant(method); constant {
			compiler.operation(bytecode.GetTableConstant, destination, firstArgument, key, named)
		} else {
			key := compiler.reserve(1, at)
			compiler.expressionAt(method, key, 1, named)
			compiler.operation(bytecode.GetTable, destination, firstArgument, key, named)
		}
		compiler.routine.MethodLookups = append(compiler.routine.MethodLookups,
			uint32(len(compiler.routine.Instructions)-1))
		firstArgument++
	} else {
		compiler.expression(call.Function, destination, 1)
	}
	openArguments := false
	for index, argument := range call.Arguments {
		count := 1
		if index == len(call.Arguments)-1 && multipleResults(argument) {
			count, openArguments = -1, true
		}
		discharge := argument.NextToken()
		if index == len(call.Arguments)-1 {
			discharge = call.LastToken()
		}
		compiler.expressionAt(argument, firstArgument+index, count, discharge)
	}
	if call.Open.Line != 0 {
		at = placed(at, call.Open)
	}
	operation := bytecode.Call
	if tail {
		operation = bytecode.TailCall
		if openArguments {
			operation = bytecode.TailCallWithTailArguments
		}
	} else if wanted < 0 {
		operation = bytecode.CallAll
		if openArguments {
			operation = bytecode.CallAllWithTailArguments
		}
	} else if openArguments {
		operation = bytecode.CallWithTailArguments
	}
	compiler.operation(operation, destination, argumentCount, max(0, wanted), at)
	if tail {
		// a host function cannot take over the frame, so its results are returned from here.
		compiler.operation(bytecode.ReturnAll, destination, 0, 0, at)
	}
}

// values compiles a list of expressions into consecutive registers. each but the last is asked
// for when the comma after it has been read. at is where the statement they belong to ends.
func (compiler *functionCompiler) values(values []syntax.Expression, destination, wanted int, at syntax.Position) {
	compiler.ensure(destination+max(1, wanted), at)
	for index, value := range values {
		count := 1
		discharge := value.NextToken()
		if index == len(values)-1 {
			count = max(0, wanted-index)
			discharge = value.LastToken()
		}
		target := destination + index
		if index >= wanted {
			target = compiler.reserve(1, at)
			count = 0
		}
		compiler.expressionAt(value, target, count, discharge)
	}
	for index := len(values); index < wanted; index++ {
		// A final expression already fills the entire requested result window.
		if len(values) != 0 {
			break
		}
		compiler.constant(destination+index, bytecode.Nil(), at)
	}
}

// where names the function being compiled as the reference's messages about a limit do.
func (compiler *functionCompiler) where() string {
	if line := compiler.routine.LineDefined; line != 0 {
		return "function at line " + strconv.Itoa(line)
	}
	return "main function"
}

func (compiler *functionCompiler) returnValues(statement *syntax.Return) {
	at := statement.Position()
	if len(statement.Values) >= maximumReturns {
		compiler.fail(at, "too many returns (limit is "+strconv.Itoa(maximumReturns)+") in "+compiler.where())
	}
	// the return is made when its last value has been read.
	at = placed(at, statement.LastToken())
	// with a to-be-closed variable in scope the values are computed first, the close handlers
	// run, and only then does the function return: so a call is not a tail call.
	closing := compiler.highestClosing() >= 0
	closeScope := func() {
		if closing {
			compiler.operation(bytecode.CloseScope, 0, 0, 0, at)
		}
	}
	if len(statement.Values) == 0 {
		closeScope()
		compiler.operation(bytecode.Return, 0, 0, 0, at)
		return
	}
	saved := compiler.next
	defer func() { compiler.next = saved }()
	if len(statement.Values) == 1 && !multipleResults(statement.Values[0]) {
		first := compiler.operand(statement.Values[0])
		closeScope()
		compiler.operation(bytecode.Return, first, 1, 0, at)
		return
	}
	first := compiler.reserve(len(statement.Values), at)
	if len(statement.Values) == 1 && !closing {
		if call, ok := statement.Values[0].(*syntax.Call); ok {
			compiler.call(call, first, -1, true)
			return
		}
	}
	open := false
	for index, value := range statement.Values {
		count := 1
		if index == len(statement.Values)-1 && multipleResults(value) {
			count, open = -1, true
		}
		discharge := value.NextToken()
		if index == len(statement.Values)-1 {
			discharge = value.LastToken()
		}
		compiler.expressionAt(value, first+index, count, discharge)
	}
	closeScope()
	if open {
		compiler.operation(bytecode.ReturnAll, first, 0, 0, at)
	} else {
		compiler.operation(bytecode.Return, first, len(statement.Values), 0, at)
	}
}

// maximumReturns is one more than the values a return statement may list, the reference's limit.
const maximumReturns = 255
