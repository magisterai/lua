package syntax

func (reader *parser) expressions() []Expression {
	expressions := []Expression{reader.expression(0)}
	for reader.accept(symbolComma) {
		expressions = append(expressions, reader.expression(0))
	}
	return expressions
}

// a binaryRule is how a token that is a binary operator binds: the higher priority first, and to
// the right when it is right associative.
type binaryRule struct {
	operator         Operator
	priority         uint8
	rightAssociative bool
}

var binaryRules = [tokenKindCount]binaryRule{
	keywordOr: {Or, 1, false}, keywordAnd: {And, 2, false},
	symbolLess: {Less, 3, false}, symbolGreater: {Greater, 3, false}, symbolLessEqual: {LessEqual, 3, false},
	symbolGreaterEqual: {GreaterEqual, 3, false}, symbolNotEqual: {NotEqual, 3, false}, symbolEqual: {Equal, 3, false},
	symbolBar: {BitOr, 4, false}, symbolTilde: {BitXor, 5, false}, symbolAmpersand: {BitAnd, 6, false},
	symbolShiftLeft: {ShiftLeft, 7, false}, symbolShiftRight: {ShiftRight, 7, false},
	symbolConcatenate: {Concatenate, 9, true},
	symbolPlus:        {Add, 10, false}, symbolMinus: {Subtract, 10, false},
	symbolStar: {Multiply, 11, false}, symbolSlash: {Divide, 11, false}, symbolDoubleSlash: {FloorDivide, 11, false},
	symbolPercent: {Modulo, 11, false}, symbolCaret: {Power, 14, true},
}

// unaryOperators is the unary operator a token is, if any. a unary operator binds tighter than
// every binary operator except exponentiation.
var unaryOperators = [tokenKindCount]Operator{
	symbolMinus: Negate, keywordNot: Not, symbolHash: Length, symbolTilde: BitNot,
}

const unaryPriority = 12

func (reader *parser) expression(minimum int) Expression {
	reader.enter()
	defer func() { reader.depth-- }()
	current := reader.current()
	var left Expression
	if operator := unaryOperators[current.kind]; operator != 0 {
		reader.take()
		left = &Unary{ExpressionNode: ExpressionNode{At: current.at},
			Operator: operator, Operand: reader.expression(unaryPriority)}
	} else {
		left = reader.primary()
	}
	reader.bound(left)
	for {
		current := reader.current()
		rule := binaryRules[current.kind]
		if priority := int(rule.priority); priority == 0 || priority < minimum {
			break
		}
		reader.take()
		nextMinimum := int(rule.priority) + 1
		if rule.rightAssociative {
			nextMinimum = int(rule.priority)
		}
		left = reader.bound(&Binary{ExpressionNode: ExpressionNode{At: current.at}, Operator: rule.operator,
			Left: left, Right: reader.expression(nextMinimum)})
	}
	return reader.bound(left)
}

func (reader *parser) primary() Expression {
	current := reader.current()
	node := ExpressionNode{At: current.at}
	switch current.kind {
	case keywordNil:
		reader.take()
		return &Literal{ExpressionNode: node, Kind: NilLiteral}
	case keywordTrue, keywordFalse:
		reader.take()
		return &Literal{ExpressionNode: node, Kind: BooleanLiteral, Boolean: current.kind == keywordTrue}
	case tokenNumber:
		reader.take()
		literal, _ := numeral(current.text)
		literal.ExpressionNode = node
		return &literal
	case tokenString:
		reader.take()
		return &Literal{ExpressionNode: node, Kind: StringLiteral, Text: current.text}
	case symbolEllipsis:
		before := reader.last()
		reader.take()
		return &Varargs{ExpressionNode: node, Before: before}
	case keywordFunction:
		reader.take()
		return reader.function(current)
	case symbolLeftBrace:
		before := reader.last()
		reader.take()
		table := reader.table(current)
		table.Before = before
		return table
	}
	return reader.suffixed()
}

// suffixed reads a name or a parenthesized expression and whatever indexes and calls follow
// it, which is all that may begin a statement.
func (reader *parser) suffixed() Expression {
	current := reader.current()
	node := ExpressionNode{At: current.at}
	var value Expression
	switch current.kind {
	case tokenName:
		reader.take()
		value = &Name{ExpressionNode: node, Text: current.text}
	case symbolLeftParenthesis:
		reader.take()
		value = &Parenthesized{ExpressionNode: node, Value: reader.expression(0)}
		reader.closing(symbolRightParenthesis, current)
	default:
		reader.fail("unexpected symbol")
	}
	for {
		reader.bound(value)
		current = reader.current()
		node = ExpressionNode{At: current.at}
		switch {
		case reader.accept(symbolDot):
			name := reader.expect(tokenName)
			value = &Index{ExpressionNode: node, Table: value,
				Key: &Literal{ExpressionNode: ExpressionNode{At: name.at}, Kind: StringLiteral, Text: name.text}}
		case reader.accept(symbolLeftBracket):
			key := reader.expression(0)
			reader.expect(symbolRightBracket)
			value = &Index{ExpressionNode: node, Table: value, Key: key}
		case reader.accept(symbolColon):
			name := reader.expect(tokenName)
			function := &Index{ExpressionNode: node, Table: value,
				Key: &Literal{ExpressionNode: ExpressionNode{At: name.at}, Kind: StringLiteral, Text: name.text}}
			open := reader.current().reported()
			value = &Call{ExpressionNode: node, Function: function, Receiver: value, Arguments: reader.arguments(),
				Open: open}
		case current.kind == symbolLeftParenthesis || current.kind == symbolLeftBrace || current.kind == tokenString:
			value = &Call{ExpressionNode: node, Function: value, Arguments: reader.arguments(), Open: current.reported()}
		default:
			return value
		}
	}
}

func (reader *parser) arguments() []Expression {
	switch opener := reader.current(); opener.kind {
	case symbolLeftParenthesis:
		reader.take()
		if reader.accept(symbolRightParenthesis) {
			return nil
		}
		arguments := reader.expressions()
		reader.closing(symbolRightParenthesis, opener)
		return arguments
	case symbolLeftBrace, tokenString:
		return []Expression{reader.bound(reader.primary())}
	}
	reader.fail("function arguments expected")
	return nil
}

// function reads a function body; opener is the function keyword that began it.
func (reader *parser) function(opener *token) *Function {
	reader.expect(symbolLeftParenthesis)
	function := &Function{ExpressionNode: ExpressionNode{At: opener.at}}
	if !reader.accept(symbolRightParenthesis) {
		for {
			if reader.accept(symbolEllipsis) {
				function.Variadic = true
				if reader.current().kind == tokenName {
					function.VarargName = reader.expect(tokenName).text
				}
				break
			}
			if reader.current().kind != tokenName {
				reader.fail("<name> or '...' expected")
			}
			function.Parameters = append(function.Parameters, reader.take().text)
			if !reader.accept(symbolComma) {
				break
			}
		}
		reader.expect(symbolRightParenthesis)
	}
	// a break does not reach a loop outside the function it is in, and the function's variables
	// are its own: its parameters, and what a parameter list that ends in ... keeps of the rest.
	loops, variables, line := reader.loops, reader.variables, reader.functionLine
	reader.loops, reader.variables, reader.functionLine = 0, 0, int(opener.line)
	if function.Variadic {
		reader.declare(1)
	}
	reader.declare(len(function.Parameters))
	function.Body = reader.block()
	reader.loops, reader.variables, reader.functionLine = loops, variables, line
	function.End = reader.current().at
	reader.closing(keywordEnd, opener)
	return function
}

func (reader *parser) table(opener *token) *Table {
	table := &Table{ExpressionNode: ExpressionNode{At: opener.at}}
	for reader.current().kind != symbolRightBrace {
		var field Field
		if reader.accept(symbolLeftBracket) {
			field.Key = reader.expression(0)
			reader.expect(symbolRightBracket)
			reader.expect(symbolAssign)
			field.Value = reader.expression(0)
		} else if reader.current().kind == tokenName && reader.token(reader.index+1).kind == symbolAssign {
			name := reader.take()
			reader.take()
			field.Key = &Literal{ExpressionNode: ExpressionNode{At: name.at}, Kind: StringLiteral, Text: name.text}
			field.Value = reader.expression(0)
		} else {
			field.Value = reader.expression(0)
		}
		table.Fields = append(table.Fields, field)
		if !reader.accept(symbolComma) && !reader.accept(symbolSemicolon) {
			break
		}
	}
	reader.closing(symbolRightBrace, opener)
	return table
}
