// Package syntax parses Lua 5.5 source into a tree, without depending on the runtime.
package syntax

import "fmt"

type Position struct {
	Offset int32
	Line   int32
	Column int32
}

type Error struct {
	At      Position
	Message string
}

func (failure *Error) Error() string {
	return fmt.Sprintf("%d:%d: %s", failure.At.Line, failure.At.Column, failure.Message)
}

type Expression interface {
	Position() Position
	LastToken() Position
	NextToken() Position
	bound(last, next Position)
}

// an ExpressionNode says where an expression is. the reference gives an instruction the line of
// the last token it had read when it made the instruction, so a compiler that is to report the
// same lines needs more than where an expression begins: Last is its last token, and Next the
// token after that.
type ExpressionNode struct {
	At   Position
	Last Position
	Next Position
}

func (node ExpressionNode) Position() Position { return node.At }

// LastToken is the expression's last token, or where it begins when the parser did not say.
func (node ExpressionNode) LastToken() Position {
	if node.Last.Line == 0 {
		return node.At
	}
	return node.Last
}

// NextToken is the token after the expression, such as the comma after an argument.
func (node ExpressionNode) NextToken() Position {
	if node.Next.Line == 0 {
		return node.LastToken()
	}
	return node.Next
}

func (node *ExpressionNode) bound(last, next Position) { node.Last, node.Next = last, next }

// LiteralKind says which field of a Literal holds its value. nil has none.
type LiteralKind uint8

const (
	NilLiteral LiteralKind = iota
	BooleanLiteral
	IntegerLiteral
	FloatLiteral
	StringLiteral
)

type Literal struct {
	ExpressionNode
	Kind    LiteralKind
	Boolean bool
	Integer int64
	Float   float64
	Text    string
}

// Operator is a unary or binary operator. the zero value is none.
type Operator uint8

const (
	Add Operator = iota + 1
	Subtract
	Multiply
	Divide
	FloorDivide
	Modulo
	Power
	Concatenate
	Equal
	NotEqual
	Less
	LessEqual
	Greater
	GreaterEqual
	And
	Or
	BitAnd
	BitOr
	BitXor
	ShiftLeft
	ShiftRight
	Negate
	Not
	Length
	BitNot
)

type Name struct {
	ExpressionNode
	Text string
}

type Unary struct {
	ExpressionNode
	Operator Operator
	Operand  Expression
}

type Binary struct {
	ExpressionNode
	Operator Operator
	Left     Expression
	Right    Expression
}

type Index struct {
	ExpressionNode
	Table Expression
	Key   Expression
}

type Call struct {
	ExpressionNode
	Function  Expression
	Arguments []Expression
	Receiver  Expression
	// Open is the token the arguments begin with: a parenthesis, a string or a brace.
	Open Position
}

type Function struct {
	ExpressionNode
	Parameters []string
	Variadic   bool
	// VarargName names the vararg table, as in function f(...t), or is empty.
	VarargName string
	Body       []Statement
	// End is where the function's closing end stands, or for a chunk its last token.
	End Position
}

type Field struct {
	Key   Expression
	Value Expression
}

type Table struct {
	ExpressionNode
	Fields []Field
	// Before is the token before the constructor's brace.
	Before Position
}

type Varargs struct {
	ExpressionNode
	// Before is the token before the dots.
	Before Position
}

type Parenthesized struct {
	ExpressionNode
	Value Expression
}

type Statement interface {
	Position() Position
	LastToken() Position
	bound(last Position)
}

// a StatementNode says where a statement begins and, in Last, where its last token is.
type StatementNode struct {
	At   Position
	Last Position
}

func (node StatementNode) Position() Position { return node.At }

func (node StatementNode) LastToken() Position {
	if node.Last.Line == 0 {
		return node.At
	}
	return node.Last
}

func (node *StatementNode) bound(last Position) { node.Last = last }

// Attribute is what a declaration says of a variable in angle brackets.
type Attribute uint8

const (
	NoAttribute Attribute = iota
	Constant
	ToBeClosed
)

// Attributes parallels Names.
type Local struct {
	StatementNode
	Names      []string
	Attributes []Attribute
	Values     []Expression
	Recursive  bool
}

// Global declares names as global variables. Collective is the form "global *". Initialized
// reports that Values initialize the names, which fails at run time for a name already defined.
type Global struct {
	StatementNode
	Names       []string
	Attributes  []Attribute
	Values      []Expression
	Collective  bool
	Initialized bool
}

type Goto struct {
	StatementNode
	Label string
}

type Label struct {
	StatementNode
	Name string
}

type Assignment struct {
	StatementNode
	Targets []Expression
	Values  []Expression
	// Definition marks the assignment a function statement makes.
	Definition bool
}

type CallStatement struct {
	StatementNode
	Call *Call
}

type Return struct {
	StatementNode
	Values []Expression
}

type Branch struct {
	Condition Expression
	Body      []Statement
	// Then is the keyword after the condition.
	Then Position
}

type If struct {
	StatementNode
	Branches []Branch
	Else     []Statement
}

type While struct {
	StatementNode
	Condition Expression
	Body      []Statement
}

type Repeat struct {
	StatementNode
	Body      []Statement
	Condition Expression
}

type NumericFor struct {
	StatementNode
	Variable string
	Start    Expression
	Limit    Expression
	Step     Expression
	Body     []Statement
	// Do is the keyword before the body.
	Do Position
}

type GenericFor struct {
	StatementNode
	Names  []string
	Values []Expression
	Body   []Statement
	Do     Position
}

type Block struct {
	StatementNode
	Body []Statement
}

type Break struct{ StatementNode }
