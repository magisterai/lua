package lua

import (
	"errors"

	"magisterai/lua/internal/bytecode"
)

// The verifier rejects unknown operations; the interpreter still refuses to guess their meaning.
var errUnknownOperation = errors.New("unknown instruction operation")

// registerWindow is the number of registers one instruction can address with eight-bit operands.
// resizeStack keeps at least this much storage beyond the live top, so the active frame's
// registers convert to a fixed-size array and operand accesses need no further bounds checks.
const registerWindow = 256

// execute runs the frames above boundary until the boundary frame returns. Every operation has
// exactly one case. Operations whose common operands are decided by an inlined rule apply that
// rule directly, and otherwise call the complete operation that begins with the same rule.
//
// The active frame's instruction position and the instruction budget live in locals. They are
// stored back before anything else can observe them: an error, a call, a return, or a callback.
// Frame-changing operations then restart from the innermost frame.
func (thread *executionThread) execute(boundary int) (int, int, error) {
activation:
	for {
		frame := &thread.frames[len(thread.frames)-1]
		if frame.routine == nil {
			done, start, count, err := thread.advanceHost(boundary)
			if done || err != nil {
				return start, count, err
			}
			continue
		}
		code, constants := frame.routine.Instructions, frame.routine.constants
		base := frame.base
		registers := (*[registerWindow]Value)(thread.stack[base:])
		position, remaining := frame.instruction, thread.remaining
		for {
			if remaining == 0 {
				thread.remaining, frame.instruction = 0, position
				return 0, 0, thread.exhaustion()
			}
			remaining--
			instruction := code[position]
			position++
			destination := instruction.Destination()
			var result Value
			var err error
			switch instruction.Operation() {
			case bytecode.Move:
				registers[destination] = registers[instruction.Left()]
				continue
			case bytecode.LoadConstant:
				registers[destination] = constants[instruction.Index()]
				continue
			case bytecode.LoadFunction:
				function := &thread.functions.at(frame.function.index()).value
				result, err = thread.plainFunction(function.code, instruction.Index()), thread.memoryError()
			case bytecode.LoadClosure:
				result, err = thread.closure(frame.function, instruction.Index(), base), thread.memoryError()
			case bytecode.GetUpvalue:
				function := &thread.functions.at(frame.function.index()).value
				result = capturedValue(function.upvalues[instruction.Left()])
			case bytecode.SetUpvalue:
				capture := thread.functions.at(frame.function.index()).value.upvalues[instruction.Left()]
				if capture.thread != nil {
					capture.thread.stack[capture.stackIndex()] = registers[destination]
				} else {
					capture.value = registers[destination]
				}
				continue
			case bytecode.CloseUpvalues:
				thread.closeUpvalues(base + destination)
				continue
			case bytecode.CreateTable:
				result, err = thread.newTable(0), thread.memoryError()
			case bytecode.Add:
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				var decided bool
				if result, decided = integerSum(left, right); !decided {
					if result, decided = floatSum(left, right); !decided {
						result, err = AddValues(left, right)
					}
				}
			case bytecode.AddConstant:
				left, right := registers[instruction.Left()], constants[instruction.Right()]
				var decided bool
				if result, decided = integerSum(left, right); !decided {
					if result, decided = floatSum(left, right); !decided {
						result, err = AddValues(left, right)
					}
				}
			case bytecode.Subtract:
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				var decided bool
				if result, decided = integerDifference(left, right); !decided {
					if result, decided = floatDifference(left, right); !decided {
						result, err = SubtractValues(left, right)
					}
				}
			case bytecode.Multiply:
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				var decided bool
				if result, decided = integerProduct(left, right); !decided {
					if result, decided = floatProduct(left, right); !decided {
						result, err = MultiplyValues(left, right)
					}
				}
			case bytecode.Divide:
				result, err = DivideValues(registers[instruction.Left()], registers[instruction.Right()])
			case bytecode.FloorDivide:
				result, err = FloorDivideValues(registers[instruction.Left()], registers[instruction.Right()])
			case bytecode.Modulo:
				result, err = ModuloValues(registers[instruction.Left()], registers[instruction.Right()])
			case bytecode.Negate:
				result, err = negateValue(registers[instruction.Left()])
			case bytecode.Not:
				result = Boolean(!registers[instruction.Left()].Truth())
			case bytecode.Length:
				result, err = thread.length(registers[instruction.Left()])
			case bytecode.Concatenate:
				result, err = thread.concatenate(registers[instruction.Left()], registers[instruction.Right()])
			case bytecode.Equal:
				result = Boolean(registers[instruction.Left()].Equal(registers[instruction.Right()]))
			case bytecode.LessThan:
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				less, integers := integerLess(left, right)
				if !integers {
					less, err = thread.lessThan(left, right)
				}
				result = Boolean(less)
			case bytecode.LessEqual:
				var lessEqual bool
				lessEqual, err = thread.lessEqual(registers[instruction.Left()], registers[instruction.Right()])
				result = Boolean(lessEqual)
			case bytecode.CompareJump:
				// The destination operand is the comparison descriptor; the next word is the branch.
				left := registers[instruction.Left()]
				var right Value
				if destination&bytecode.CompareConstant != 0 {
					right = constants[instruction.Right()]
				} else {
					right = registers[instruction.Right()]
				}
				var holds, decided bool
				switch destination & 3 {
				case bytecode.CompareEqual:
					if holds, decided = identicalValues(left, right); !decided {
						holds = left.Equal(right)
					}
				case bytecode.CompareLess:
					if holds, decided = integerLess(left, right); !decided {
						holds, err = thread.lessThan(left, right)
					}
				case bytecode.CompareLessEqual:
					if holds, decided = integerLessEqual(left, right); !decided {
						holds, err = thread.lessEqual(left, right)
					}
				}
				if err != nil {
					break
				}
				extension := code[position]
				position++
				if holds != (destination&bytecode.CompareInvert != 0) {
					position += extension.Displacement()
				}
				continue
			case bytecode.Jump:
				position += instruction.Displacement()
				continue
			case bytecode.JumpIfFalse:
				if !registers[destination].Truth() {
					position += instruction.ConditionalDisplacement()
				}
				continue
			case bytecode.NumericForPrepare:
				exit := position + instruction.ConditionalDisplacement()
				var run bool
				if run, err = prepareNumericLoop((*[3]Value)(registers[destination : destination+3])); err == nil {
					if !run {
						position = exit
					}
					continue
				}
			case bytecode.NumericForLoop:
				control, body := (*[3]Value)(registers[destination:destination+3]), position+instruction.ConditionalDisplacement()
				again, integers := advanceIntegerLoop(control)
				if !integers {
					again = advanceFloatLoop(control)
				}
				if again {
					position = body
				}
				continue
			case bytecode.GenericForCall:
				// the iterator, state, and control value move up so the results land on the loop variables.
				thread.remaining, frame.instruction = remaining, position
				registers[destination+4], registers[destination+3] = registers[destination+2], registers[destination+1]
				registers[destination+2] = registers[destination]
				function := base + destination + 2
				if err := thread.enterFixed(registers[destination+2], function+1, 2, function,
					instruction.Left()); err != nil {
					return 0, 0, err
				}
				continue activation
			case bytecode.GenericForLoop:
				if registers[destination+2].Kind() != NilKind {
					position += instruction.ConditionalDisplacement()
				}
				continue
			case bytecode.GetTable:
				container, key := registers[instruction.Left()], registers[instruction.Right()]
				if container.Kind() == TableKind {
					if slot := thread.tables.at(container.index()).value.arraySlot(key); slot != nil {
						result = *slot
						break
					}
				}
				result, err = thread.rawGet(container, key)
			case bytecode.GetTableConstant:
				result, err = thread.rawGet(registers[instruction.Left()], constants[instruction.Right()])
			case bytecode.SetTable:
				container, key := registers[destination], registers[instruction.Left()]
				if container.Kind() == TableKind {
					if slot := thread.tables.at(container.index()).value.arraySlot(key); slot != nil {
						*slot = registers[instruction.Right()]
						continue
					}
				}
				if err = thread.rawSet(container, key, registers[instruction.Right()]); err == nil {
					continue
				}
			case bytecode.Call:
				thread.remaining, frame.instruction = remaining, position
				function := base + destination
				if err := thread.enterFixed(registers[destination], function+1,
					instruction.Left(), function, instruction.Right()); err != nil {
					return 0, 0, err
				}
				continue activation
			case bytecode.TailCall:
				thread.remaining, frame.instruction = remaining, position
				function := base + destination
				if err := thread.enter(registers[destination], nil, function+1,
					instruction.Left(), frame.returnBase, int(frame.expectedResults), true); err != nil {
					return 0, 0, err
				}
				continue activation
			case bytecode.CallAll, bytecode.CallWithTailArguments,
				bytecode.CallAllWithTailArguments, bytecode.TailCallWithTailArguments:
				thread.remaining, frame.instruction = remaining, position
				operation, function := instruction.Operation(), base+destination
				count, expected := instruction.Left(), instruction.Right()
				if operation != bytecode.CallAll {
					if count, err = thread.openCount(frame, function+1); err != nil {
						return 0, 0, err
					}
				}
				if operation == bytecode.CallAll || operation == bytecode.CallAllWithTailArguments {
					expected = -1
				}
				reuse := operation == bytecode.TailCallWithTailArguments
				if err := thread.enter(registers[destination], nil, function+1,
					count, function, expected, reuse); err != nil {
					return 0, 0, err
				}
				continue activation
			case bytecode.Return:
				thread.remaining, frame.instruction = remaining, position
				if done, start, count := thread.finish(base+destination, instruction.Left(), boundary); done {
					return start, count, nil
				}
				continue activation
			case bytecode.ReturnAll:
				thread.remaining, frame.instruction = remaining, position
				count, err := thread.openCount(frame, base+destination)
				if err != nil {
					return 0, 0, err
				}
				if done, start, count := thread.finish(base+destination, count, boundary); done {
					return start, count, nil
				}
				continue activation
			case bytecode.LoadVarargs:
				// A verified fixed count fits the frame. It still restarts, so every use of
				// variableArguments follows the one rule its open form requires.
				thread.remaining, frame.instruction = remaining, position
				thread.variableArguments(frame, base+destination, instruction.Left())
				continue activation
			case bytecode.LoadAllVarargs:
				// An open list can grow the stack, which invalidates the register window.
				thread.remaining, frame.instruction = remaining, position
				thread.variableArguments(frame, base+destination, -1)
				continue activation
			case bytecode.SetListAll:
				if err = thread.setList(frame, registers[destination], base+instruction.Left(),
					instruction.Right()); err == nil {
					continue
				}
			default:
				err = errUnknownOperation
			}
			if err != nil {
				thread.remaining, frame.instruction = remaining, position
				return 0, 0, err
			}
			// Publish a result only after success: the destination may be a captured local.
			registers[destination] = result
		}
	}
}
