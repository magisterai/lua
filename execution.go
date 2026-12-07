package lua

import (
	"errors"
	"math"

	"github.com/magisterai/lua/internal/bytecode"
)

// the verifier rejects unknown operations; the interpreter still refuses to guess their meaning.
var errUnknownOperation = errors.New("unknown instruction operation")

// registerWindow is the number of registers one instruction can address with eight-bit operands.
// resizeStack keeps at least this much storage beyond the live top, so the active frame's
// registers convert to a fixed-size array and operand accesses need no further bounds checks.
const registerWindow = 256

// execute runs the frames above boundary until the boundary frame returns. every operation has
// exactly one case. operations whose common operands are decided by an inlined rule apply that
// rule directly, and otherwise call the complete operation that begins with the same rule.
//
// the active frame's instruction position and the instruction budget live in locals. they are
// stored back before anything else can observe them: an error, a call, a return, or a callback.
// frame-changing operations then restart from the innermost frame.
//
// no value computed per instruction may stay live across a call: the compiler would then store it
// to the stack on every instruction. a case that needs an operand after a call reads it first,
// and the failure path rereads the instruction from the frame.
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
				result, err = thread.pacedFunction(frame.function, instruction.Index())
			case bytecode.LoadClosure:
				result, err = thread.pacedClosure(frame.function, instruction.Index(), base)
			case bytecode.GetUpvalue:
				function := &thread.functions.at(frame.function.index()).value
				result = capturedValue(function.upvalues[instruction.Left()])
			case bytecode.SetUpvalue:
				capture := thread.functions.at(frame.function.index()).value.upvalues[instruction.Left()]
				if capture.thread != nil {
					capture.thread.stack[capture.stackIndex()] = registers[destination]
					if thread.marking && capture.thread != thread {
						// another coroutine's stack is not traversed again unless that coroutine
						// is still reachable; the closures sharing this variable may be.
						thread.barrier(registers[destination])
					}
				} else {
					capture.value = registers[destination]
					if thread.marking {
						thread.barrier(capture.value)
					}
				}
				continue
			case bytecode.CloseUpvalues:
				thread.closeUpvalues(base + destination)
				continue
			case bytecode.CloseScope:
				thread.remaining, frame.instruction = remaining, position
				if err := thread.closeScope(base + destination); err != nil {
					return 0, 0, err
				}
				continue activation
			case bytecode.MarkClose:
				if err = thread.markClose(base+destination, constants[instruction.Index()]); err == nil {
					continue
				}
			case bytecode.RequireUndefined:
				if registers[destination].Kind() == NilKind {
					continue
				}
				err = thread.definedError(constants[instruction.Index()])
			case bytecode.CreateTable:
				result, err = thread.pacedTable(instruction.Index())
			// a float result is stored from where it was computed. sent through the common result
			// path it would cross to an integer register and back on every iteration of a loop.
			case bytecode.Add:
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				var decided bool
				if result, decided = integerSum(left, right); !decided {
					if left.Kind() == FloatKind && right.Kind() == FloatKind {
						registers[destination] = Float(math.Float64frombits(left.payload) + math.Float64frombits(right.payload))
						continue
					}
					if first, numeric := floatOperand(left); numeric {
						if second, numeric := floatOperand(right); numeric {
							registers[destination] = Float(first + second)
							continue
						}
					}
					result, err = AddValues(left, right)
				}
			case bytecode.AddConstant:
				left, right := registers[instruction.Left()], constants[instruction.Right()]
				var decided bool
				if result, decided = integerSum(left, right); !decided {
					if left.Kind() == FloatKind && right.Kind() == FloatKind {
						registers[destination] = Float(math.Float64frombits(left.payload) + math.Float64frombits(right.payload))
						continue
					}
					if first, numeric := floatOperand(left); numeric {
						if second, numeric := floatOperand(right); numeric {
							registers[destination] = Float(first + second)
							continue
						}
					}
					result, err = AddValues(left, right)
				}
			case bytecode.Subtract:
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				var decided bool
				if result, decided = integerDifference(left, right); !decided {
					if left.Kind() == FloatKind && right.Kind() == FloatKind {
						registers[destination] = Float(math.Float64frombits(left.payload) - math.Float64frombits(right.payload))
						continue
					}
					if first, numeric := floatOperand(left); numeric {
						if second, numeric := floatOperand(right); numeric {
							registers[destination] = Float(first - second)
							continue
						}
					}
					result, err = SubtractValues(left, right)
				}
			case bytecode.Multiply:
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				var decided bool
				if result, decided = integerProduct(left, right); !decided {
					if left.Kind() == FloatKind && right.Kind() == FloatKind {
						registers[destination] = Float(math.Float64frombits(left.payload) * math.Float64frombits(right.payload))
						continue
					}
					if first, numeric := floatOperand(left); numeric {
						if second, numeric := floatOperand(right); numeric {
							registers[destination] = Float(first * second)
							continue
						}
					}
					result, err = MultiplyValues(left, right)
				}
			case bytecode.Divide:
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				if first, numeric := floatOperand(left); numeric {
					if second, numeric := floatOperand(right); numeric {
						registers[destination] = Float(first / second)
						continue
					}
				}
				result, err = DivideValues(left, right)
			case bytecode.FloorDivide:
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				var decided bool
				if result, decided = integerQuotient(left, right); !decided {
					result, err = FloorDivideValues(left, right)
				}
			case bytecode.Modulo:
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				var decided bool
				if result, decided = integerRemainder(left, right); !decided {
					result, err = ModuloValues(left, right)
				}
			case bytecode.BitAnd:
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				if left.Kind() == IntegerKind && right.Kind() == IntegerKind {
					registers[destination] = Integer(int64(left.payload & right.payload))
					continue
				}
				result, err = binaryArithmetic(bytecode.BitAnd, left, right)
			case bytecode.BitOr:
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				if left.Kind() == IntegerKind && right.Kind() == IntegerKind {
					registers[destination] = Integer(int64(left.payload | right.payload))
					continue
				}
				result, err = binaryArithmetic(bytecode.BitOr, left, right)
			case bytecode.BitXor:
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				if left.Kind() == IntegerKind && right.Kind() == IntegerKind {
					registers[destination] = Integer(int64(left.payload ^ right.payload))
					continue
				}
				result, err = binaryArithmetic(bytecode.BitXor, left, right)
			case bytecode.ShiftLeft:
				// a count from 0 to 63 is the usual one; any other has rules of its own.
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				if left.Kind() == IntegerKind && right.Kind() == IntegerKind && right.payload < 64 {
					registers[destination] = Integer(int64(left.payload << right.payload))
					continue
				}
				result, err = binaryArithmetic(bytecode.ShiftLeft, left, right)
			case bytecode.ShiftRight:
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				if left.Kind() == IntegerKind && right.Kind() == IntegerKind && right.payload < 64 {
					registers[destination] = Integer(int64(left.payload >> right.payload))
					continue
				}
				result, err = binaryArithmetic(bytecode.ShiftRight, left, right)
			case bytecode.Power:
				result, err = binaryArithmetic(bytecode.Power, registers[instruction.Left()],
					registers[instruction.Right()])
			case bytecode.BitNot:
				result, err = bitNotValue(registers[instruction.Left()])
			case bytecode.Negate:
				result, err = negateValue(registers[instruction.Left()])
			case bytecode.Not:
				result = Boolean(!registers[instruction.Left()].Truth())
			case bytecode.Length:
				result, err = thread.length(registers[instruction.Left()])
			case bytecode.Concatenate:
				result, err = thread.pacedConcatenate(registers[instruction.Left()], registers[instruction.Right()])
			case bytecode.Equal:
				left, right := registers[instruction.Left()], registers[instruction.Right()]
				equal := left.Equal(right)
				if !equal && comparableObjects(left, right) {
					err = errMetamethod
				}
				result = Boolean(equal)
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
				// the destination operand is the comparison descriptor; the next word is the branch.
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
					if !holds && comparableObjects(left, right) {
						err = errMetamethod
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
			case bytecode.JumpIfTrue:
				if registers[destination].Truth() {
					position += instruction.ConditionalDisplacement()
				}
				continue
			case bytecode.ConsumeJumpIfFalse:
				truth := registers[destination].Truth()
				registers[destination] = Boolean(truth)
				if !truth {
					position += instruction.ConditionalDisplacement()
				}
				continue
			case bytecode.ConsumeJumpIfTrue:
				truth := registers[destination].Truth()
				registers[destination] = Boolean(truth)
				if truth {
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
				thread.remaining, frame.instruction = remaining, position
				entered, err := thread.iterate(base+destination, instruction.Left())
				if err != nil {
					return 0, 0, err
				}
				if entered {
					continue activation
				}
				continue
			case bytecode.GenericForLoop:
				if registers[destination+2].Kind() != NilKind {
					position += instruction.ConditionalDisplacement()
				}
				continue
			case bytecode.GetTable:
				container, key := registers[instruction.Left()], registers[instruction.Right()]
				if container.Kind() == TableKind {
					table := &thread.tables.at(container.index()).value
					if slot := table.arraySlot(key); slot != nil && table.settles(slot) {
						result = *slot
						break
					}
				}
				result, err = thread.read(container, key, false)
			case bytecode.GetTableConstant:
				container, key := registers[instruction.Left()], constants[instruction.Right()]
				if container.Kind() == TableKind {
					slots := thread.tables.at(container.index()).value.entries.slots
					if index := int(frame.routine.hints[position-1]); index < len(slots) && slots[index].key == key &&
						slots[index].value.Kind() != NilKind {
						result = slots[index].value
						break
					}
				}
				result, err = thread.readConstant(container, key, &frame.routine.hints[position-1])
			case bytecode.SetTable:
				container, key := registers[destination], registers[instruction.Left()]
				if container.Kind() == TableKind {
					table := &thread.tables.at(container.index()).value
					if slot := table.arraySlot(key); slot != nil && table.settles(slot) {
						*slot = registers[instruction.Right()]
						if thread.marking {
							thread.barrier(*slot)
						}
						continue
					}
				}
				if err = thread.write(container, key, registers[instruction.Right()], false); err == nil {
					continue
				}
			case bytecode.SetTableConstant:
				container, key := registers[destination], constants[instruction.Left()]
				if value := registers[instruction.Right()]; container.Kind() == TableKind && value.Kind() != NilKind {
					slots := thread.tables.at(container.index()).value.entries.slots
					// replacing a present value changes no counts and consults no metatable.
					if index := int(frame.routine.hints[position-1]); index < len(slots) && slots[index].key == key &&
						slots[index].value.Kind() != NilKind {
						slots[index].value = value
						if thread.marking {
							thread.barrier(value)
						}
						continue
					}
				}
				if err = thread.writeConstant(container, key, registers[instruction.Right()],
					&frame.routine.hints[position-1]); err == nil {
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
					instruction.Left(), function, -1, true); err != nil {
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
				if reuse {
					expected = -1
				}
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
				// a verified fixed count fits the frame. it still restarts, so every use of
				// variableArguments follows the one rule its open form requires.
				thread.remaining, frame.instruction = remaining, position
				thread.variableArguments(frame, base+destination, instruction.Left())
				continue activation
			case bytecode.LoadAllVarargs:
				// an open list can grow the stack, which invalidates the register window.
				thread.remaining, frame.instruction = remaining, position
				thread.variableArguments(frame, base+destination, -1)
				continue activation
			case bytecode.VarargIndex:
				result = frame.varargIndex(thread, registers[instruction.Left()])
			case bytecode.PackVarargs:
				thread.remaining, frame.instruction = remaining, position
				if err = thread.packVarargs(frame, base+destination); err == nil {
					continue
				}
			case bytecode.UnpackVarargs:
				thread.remaining, frame.instruction = remaining, position
				if err = thread.tableVarargs(frame, base+destination, instruction.Left(),
					registers[instruction.Right()]); err == nil {
					continue activation
				}
			case bytecode.UnpackAllVarargs:
				thread.remaining, frame.instruction = remaining, position
				if err = thread.tableVarargs(frame, base+destination, -1, registers[instruction.Left()]); err == nil {
					continue activation
				}
			case bytecode.SetListAll:
				if err = thread.setListAll(frame, registers[destination], base+instruction.Left(),
					instruction.Right()); err == nil {
					continue
				}
			default:
				// SetList and ConcatenateRun are not cases of this switch, and are handed their
				// operands and not the instruction: as a case, or given the instruction, SetList
				// made the loop that reads a field 3 to 5% slower.
				switch err = errUnknownOperation; instruction.Operation() {
				case bytecode.SetList:
					err = thread.setList(registers[destination], base+instruction.Left(), instruction.Right())
				case bytecode.ConcatenateRun:
					err = thread.concatenateRun(frame, base+destination, base+instruction.Left(), instruction.Right())
				}
				if err == nil {
					continue
				}
			}
			if err != nil {
				thread.remaining, frame.instruction = remaining, position
				// a fallback that completed the instruction, or entered a handler for it, goes on
				// from the innermost frame without leaving the loop.
				if err = thread.rescue(frame, err); err == errResume {
					continue activation
				}
				return 0, 0, err
			}
			// publish a result only after success: the destination may be a captured local.
			registers[destination] = result
		}
	}
}
