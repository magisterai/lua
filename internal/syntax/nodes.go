// Package syntax parses the supported Lua source subset without depending on the runtime.
package syntax

import "fmt"

type Position struct {
	Offset int
	Line   int
	Column int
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
	expressionNode()
}

type ExpressionNode struct{ At Position }

func (node ExpressionNode) Position() Position { return node.At }
func (node ExpressionNode) expressionNode()    {}

type Literal struct {
	ExpressionNode
	Kind string
	Text string
}

type Name struct {
	ExpressionNode
	Text string
}

type Unary struct {
	ExpressionNode
	Operator string
	Operand  Expression
}

type Binary struct {
	ExpressionNode
	Operator string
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
}

type Function struct {
	ExpressionNode
	Parameters []string
	Variadic   bool
	// VarargName names the vararg table, as in function f(...t), or is empty.
	VarargName string
	Body       []Statement
}

type Field struct {
	Key   Expression
	Value Expression
}

type Table struct {
	ExpressionNode
	Fields []Field
}

type Varargs struct{ ExpressionNode }

type Parenthesized struct {
	ExpressionNode
	Value Expression
}

type Statement interface {
	Position() Position
	statementNode()
}

type StatementNode struct{ At Position }

func (node StatementNode) Position() Position { return node.At }
func (node StatementNode) statementNode()     {}

// Attributes parallels Names: "", "const", or "close".
type Local struct {
	StatementNode
	Names      []string
	Attributes []string
	Values     []Expression
	Recursive  bool
}

// Global declares names as global variables. Collective is the form "global *". Initialized
// reports that Values initialize the names, which fails at run time for a name already defined.
type Global struct {
	StatementNode
	Names       []string
	Attributes  []string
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
}

type GenericFor struct {
	StatementNode
	Names  []string
	Values []Expression
	Body   []Statement
}

type Block struct {
	StatementNode
	Body []Statement
}

type Break struct{ StatementNode }
