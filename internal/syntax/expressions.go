package syntax

func (reader *parser) expressions() []Expression {
	expressions := []Expression{reader.expression(0)}
	for reader.accept(",") {
		expressions = append(expressions, reader.expression(0))
	}
	return expressions
}

func precedence(operator string) (int, bool) {
	switch operator {
	case "or":
		return 1, false
	case "and":
		return 2, false
	case "<", ">", "<=", ">=", "~=", "==":
		return 3, false
	case "|":
		return 4, false
	case "~":
		return 5, false
	case "&":
		return 6, false
	case "<<", ">>":
		return 7, false
	case "..":
		return 9, true
	case "+", "-":
		return 10, false
	case "*", "/", "//", "%":
		return 11, false
	case "^":
		return 14, true
	default:
		return 0, false
	}
}

func (reader *parser) expression(minimum int) Expression {
	reader.enter()
	defer func() { reader.depth-- }()
	current := reader.current()
	var left Expression
	if current.kind == "-" || current.kind == "not" || current.kind == "#" || current.kind == "~" {
		reader.take()
		// unary operators bind tighter than every binary operator except exponentiation.
		left = &Unary{ExpressionNode: ExpressionNode{At: current.at},
			Operator: current.kind, Operand: reader.expression(12)}
	} else {
		left = reader.primary()
	}
	for {
		operator := reader.current()
		priority, rightAssociative := precedence(operator.kind)
		if priority == 0 || priority < minimum {
			break
		}
		reader.take()
		nextMinimum := priority + 1
		if rightAssociative {
			nextMinimum = priority
		}
		left = &Binary{ExpressionNode: ExpressionNode{At: operator.at}, Operator: operator.kind,
			Left: left, Right: reader.expression(nextMinimum)}
	}
	return left
}

func (reader *parser) primary() Expression {
	current := reader.current()
	node := ExpressionNode{At: current.at}
	switch current.kind {
	case "nil", "true", "false", "number", "string":
		reader.take()
		return &Literal{ExpressionNode: node, Kind: current.kind, Text: current.text}
	case "...":
		reader.take()
		return &Varargs{ExpressionNode: node}
	case "function":
		reader.take()
		return reader.function(current)
	case "{":
		reader.take()
		return reader.table(current)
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
	case "name":
		reader.take()
		value = &Name{ExpressionNode: node, Text: current.text}
	case "(":
		reader.take()
		value = &Parenthesized{ExpressionNode: node, Value: reader.expression(0)}
		reader.closing(")", current)
	default:
		reader.fail("unexpected symbol")
	}
	for {
		current = reader.current()
		node = ExpressionNode{At: current.at}
		switch {
		case reader.accept("."):
			name := reader.expect("name")
			value = &Index{ExpressionNode: node, Table: value,
				Key: &Literal{ExpressionNode: ExpressionNode{At: name.at}, Kind: "string", Text: name.text}}
		case reader.accept("["):
			key := reader.expression(0)
			reader.expect("]")
			value = &Index{ExpressionNode: node, Table: value, Key: key}
		case reader.accept(":"):
			name := reader.expect("name")
			function := &Index{ExpressionNode: node, Table: value,
				Key: &Literal{ExpressionNode: ExpressionNode{At: name.at}, Kind: "string", Text: name.text}}
			value = &Call{ExpressionNode: node, Function: function, Receiver: value, Arguments: reader.arguments()}
		case current.kind == "(" || current.kind == "{" || current.kind == "string":
			value = &Call{ExpressionNode: node, Function: value, Arguments: reader.arguments()}
		default:
			return value
		}
	}
}

func (reader *parser) arguments() []Expression {
	switch opener := reader.current(); opener.kind {
	case "(":
		reader.take()
		if reader.accept(")") {
			return nil
		}
		arguments := reader.expressions()
		reader.closing(")", opener)
		return arguments
	case "{", "string":
		return []Expression{reader.primary()}
	}
	reader.fail("function arguments expected")
	return nil
}

// function reads a function body; opener is the function keyword that began it.
func (reader *parser) function(opener *token) *Function {
	reader.expect("(")
	function := &Function{ExpressionNode: ExpressionNode{At: opener.at}}
	if !reader.accept(")") {
		for {
			if reader.accept("...") {
				function.Variadic = true
				if reader.current().kind == "name" {
					function.VarargName = reader.expect("name").text
				}
				break
			}
			if reader.current().kind != "name" {
				reader.fail("<name> or '...' expected")
			}
			function.Parameters = append(function.Parameters, reader.take().text)
			if !reader.accept(",") {
				break
			}
		}
		reader.expect(")")
	}
	// a break does not reach a loop outside the function it is in.
	loops := reader.loops
	reader.loops = 0
	function.Body = reader.block()
	reader.loops = loops
	reader.closing("end", opener)
	return function
}

func (reader *parser) table(opener *token) *Table {
	table := &Table{ExpressionNode: ExpressionNode{At: opener.at}}
	for reader.current().kind != "}" {
		var field Field
		if reader.accept("[") {
			field.Key = reader.expression(0)
			reader.expect("]")
			reader.expect("=")
			field.Value = reader.expression(0)
		} else if reader.current().kind == "name" && reader.token(reader.index+1).kind == "=" {
			name := reader.take()
			reader.take()
			field.Key = &Literal{ExpressionNode: ExpressionNode{At: name.at}, Kind: "string", Text: name.text}
			field.Value = reader.expression(0)
		} else {
			field.Value = reader.expression(0)
		}
		table.Fields = append(table.Fields, field)
		if !reader.accept(",") && !reader.accept(";") {
			break
		}
	}
	reader.closing("}", opener)
	return table
}
