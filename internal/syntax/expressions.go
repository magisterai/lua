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
	current := reader.take()
	node := ExpressionNode{At: current.at}
	var value Expression
	switch current.kind {
	case "nil", "true", "false", "number", "string":
		return &Literal{ExpressionNode: node, Kind: current.kind, Text: current.text}
	case "...":
		return &Varargs{ExpressionNode: node}
	case "function":
		return reader.function(current.at)
	case "{":
		return reader.table(current.at)
	case "name":
		value = &Name{ExpressionNode: node, Text: current.text}
	case "(":
		value = &Parenthesized{ExpressionNode: node, Value: reader.expression(0)}
		reader.expect(")")
	default:
		reader.fail(current.at, "expected expression, found "+current.kind)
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
	if reader.accept("(") {
		if reader.accept(")") {
			return nil
		}
		arguments := reader.expressions()
		reader.expect(")")
		return arguments
	}
	if reader.current().kind == "{" || reader.current().kind == "string" {
		return []Expression{reader.primary()}
	}
	reader.fail(reader.current().at, "expected call arguments")
	return nil
}

func (reader *parser) function(at Position) *Function {
	reader.expect("(")
	function := &Function{ExpressionNode: ExpressionNode{At: at}}
	if !reader.accept(")") {
		for {
			if reader.accept("...") {
				function.Variadic = true
				if reader.current().kind == "name" {
					function.VarargName = reader.expect("name").text
				}
				break
			}
			function.Parameters = append(function.Parameters, reader.expect("name").text)
			if !reader.accept(",") {
				break
			}
		}
		reader.expect(")")
	}
	function.Body = reader.block()
	reader.expect("end")
	return function
}

func (reader *parser) table(at Position) *Table {
	table := &Table{ExpressionNode: ExpressionNode{At: at}}
	for !reader.accept("}") {
		var field Field
		if reader.accept("[") {
			field.Key = reader.expression(0)
			reader.expect("]")
			reader.expect("=")
			field.Value = reader.expression(0)
		} else if reader.current().kind == "name" && reader.tokens[reader.index+1].kind == "=" {
			name := reader.take()
			reader.take()
			field.Key = &Literal{ExpressionNode: ExpressionNode{At: name.at}, Kind: "string", Text: name.text}
			field.Value = reader.expression(0)
		} else {
			field.Value = reader.expression(0)
		}
		table.Fields = append(table.Fields, field)
		if !reader.accept(",") && !reader.accept(";") {
			reader.expect("}")
			break
		}
	}
	return table
}
