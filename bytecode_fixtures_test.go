package lua

import "magisterai/lua/internal/bytecode"

type Routine = bytecode.Routine
type Constant = bytecode.Constant
type Capture = bytecode.Capture
type Instruction = bytecode.Instruction
type Operation = bytecode.Operation

func ScalarConstant(value Value) Constant {
	switch value.Kind() {
	case NilKind:
		return bytecode.Nil()
	case BooleanKind:
		return bytecode.Boolean(value.Truth())
	case IntegerKind:
		return bytecode.Integer(int64(value.payload))
	case FloatKind:
		number, _ := value.Float()
		return bytecode.Float(number)
	default:
		return Constant{Kind: 255}
	}
}
func TextConstant(text string) Constant { return bytecode.TextConstant(text) }
func NewProgram(routines []Routine) (*Program, error) {
	code, err := bytecode.NewProgram(routines)
	if err != nil {
		return nil, err
	}
	return &Program{code: code}, nil
}

const (
	LoadConstant              = bytecode.LoadConstant
	LoadFunction              = bytecode.LoadFunction
	Move                      = bytecode.Move
	Add                       = bytecode.Add
	Subtract                  = bytecode.Subtract
	Multiply                  = bytecode.Multiply
	Divide                    = bytecode.Divide
	FloorDivide               = bytecode.FloorDivide
	Modulo                    = bytecode.Modulo
	Equal                     = bytecode.Equal
	LessThan                  = bytecode.LessThan
	Jump                      = bytecode.Jump
	JumpIfFalse               = bytecode.JumpIfFalse
	GetTable                  = bytecode.GetTable
	SetTable                  = bytecode.SetTable
	Call                      = bytecode.Call
	TailCall                  = bytecode.TailCall
	Return                    = bytecode.Return
	LoadClosure               = bytecode.LoadClosure
	GetUpvalue                = bytecode.GetUpvalue
	SetUpvalue                = bytecode.SetUpvalue
	CloseUpvalues             = bytecode.CloseUpvalues
	CreateTable               = bytecode.CreateTable
	Negate                    = bytecode.Negate
	Not                       = bytecode.Not
	Length                    = bytecode.Length
	LessEqual                 = bytecode.LessEqual
	Concatenate               = bytecode.Concatenate
	CallAll                   = bytecode.CallAll
	CallWithTailArguments     = bytecode.CallWithTailArguments
	CallAllWithTailArguments  = bytecode.CallAllWithTailArguments
	TailCallWithTailArguments = bytecode.TailCallWithTailArguments
	ReturnAll                 = bytecode.ReturnAll
	LoadVarargs               = bytecode.LoadVarargs
	LoadAllVarargs            = bytecode.LoadAllVarargs
	SetListAll                = bytecode.SetListAll
)

var (
	Encode                = bytecode.Encode
	EncodeConstant        = bytecode.EncodeConstant
	EncodeFunction        = bytecode.EncodeFunction
	EncodeClosure         = bytecode.EncodeClosure
	EncodeJump            = bytecode.EncodeJump
	EncodeConditionalJump = bytecode.EncodeConditionalJump
)
