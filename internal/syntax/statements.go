package syntax

import "fmt"

type parser struct {
	tokens []token
	index  int
	depth  int
}

// Parse returns a bounded syntax tree. Only deliberate syntax failures are recovered.
func Parse(source string) (body []Statement, err error) {
	defer func() {
		if failure := recover(); failure != nil {
			if syntaxError, ok := failure.(*Error); ok {
				body, err = nil, syntaxError
			} else {
				panic(failure)
			}
		}
	}()
	if len(source) > 1<<20 {
		return nil, &Error{At: Position{Line: 1, Column: 1}, Message: "source exceeds 1 MiB limit"}
	}
	scanner := lexer{source: source, line: 1, column: 1}
	reader := parser{}
	for {
		next := scanner.next()
		reader.tokens = append(reader.tokens, next)
		if next.kind == "eof" {
			break
		}
	}
	body = reader.block()
	reader.expect("eof")
	return body, nil
}

func (reader *parser) current() token { return reader.tokens[reader.index] }

func (reader *parser) take() token {
	current := reader.current()
	if current.kind != "eof" {
		reader.index++
	}
	return current
}

func (reader *parser) accept(kind string) bool {
	if reader.current().kind != kind {
		return false
	}
	reader.take()
	return true
}

func (reader *parser) fail(at Position, message string) { panic(&Error{At: at, Message: message}) }

func (reader *parser) expect(kind string) token {
	current := reader.current()
	if current.kind != kind {
		reader.fail(current.at, fmt.Sprintf("expected %q, found %q", kind, current.kind))
	}
	return reader.take()
}

func (reader *parser) enter() {
	reader.depth++
	if reader.depth > 200 {
		reader.fail(reader.current().at, "syntax nesting exceeds 200")
	}
}

func blockEnd(kind string) bool {
	return kind == "eof" || kind == "end" || kind == "else" || kind == "elseif" || kind == "until"
}

func (reader *parser) block() []Statement {
	reader.enter()
	defer func() { reader.depth-- }()
	var statements []Statement
	for !blockEnd(reader.current().kind) {
		if reader.accept(";") {
			continue
		}
		statement := reader.statement()
		statements = append(statements, statement)
		if _, returned := statement.(*Return); returned {
			reader.accept(";")
			if !blockEnd(reader.current().kind) {
				reader.fail(reader.current().at, "return must be the final statement in a block")
			}
		}
	}
	return statements
}

func (reader *parser) statement() Statement {
	current := reader.current()
	node := StatementNode{At: current.at}
	switch current.kind {
	case "local":
		reader.take()
		if reader.accept("function") {
			name := reader.expect("name")
			function := reader.function(current.at)
			return &Local{StatementNode: node, Names: []string{name.text}, Values: []Expression{function}, Recursive: true}
		}
		names := []string{reader.expect("name").text}
		for reader.accept(",") {
			names = append(names, reader.expect("name").text)
		}
		if reader.current().kind == "<" {
			reader.fail(reader.current().at, "local variable attributes are not implemented")
		}
		var values []Expression
		if reader.accept("=") {
			values = reader.expressions()
		}
		return &Local{StatementNode: node, Names: names, Values: values}
	case "return":
		reader.take()
		var values []Expression
		if !blockEnd(reader.current().kind) && reader.current().kind != ";" {
			values = reader.expressions()
		}
		return &Return{StatementNode: node, Values: values}
	case "do":
		reader.take()
		body := reader.block()
		reader.expect("end")
		return &Block{StatementNode: node, Body: body}
	case "while":
		reader.take()
		condition := reader.expression(0)
		reader.expect("do")
		body := reader.block()
		reader.expect("end")
		return &While{StatementNode: node, Condition: condition, Body: body}
	case "repeat":
		reader.take()
		body := reader.block()
		reader.expect("until")
		return &Repeat{StatementNode: node, Body: body, Condition: reader.expression(0)}
	case "if":
		reader.take()
		statement := &If{StatementNode: node}
		for {
			condition := reader.expression(0)
			reader.expect("then")
			statement.Branches = append(statement.Branches, Branch{Condition: condition, Body: reader.block()})
			if !reader.accept("elseif") {
				break
			}
		}
		if reader.accept("else") {
			statement.Else = reader.block()
		}
		reader.expect("end")
		return statement
	case "break":
		reader.take()
		return &Break{StatementNode: node}
	case "function":
		reader.take()
		name := reader.expect("name")
		var target Expression = &Name{ExpressionNode: ExpressionNode{At: name.at}, Text: name.text}
		for reader.accept(".") {
			field := reader.expect("name")
			target = &Index{ExpressionNode: ExpressionNode{At: field.at}, Table: target,
				Key: &Literal{ExpressionNode: ExpressionNode{At: field.at}, Kind: "string", Text: field.text}}
		}
		method := reader.accept(":")
		if method {
			field := reader.expect("name")
			target = &Index{ExpressionNode: ExpressionNode{At: field.at}, Table: target,
				Key: &Literal{ExpressionNode: ExpressionNode{At: field.at}, Kind: "string", Text: field.text}}
		}
		function := reader.function(current.at)
		if method {
			function.Parameters = append([]string{"self"}, function.Parameters...)
		}
		return &Assignment{StatementNode: node, Targets: []Expression{target}, Values: []Expression{function}}
	case "for":
		reader.take()
		return reader.forLoop(node)
	case "global", "goto", "::":
		reader.fail(current.at, current.kind+" statements are not implemented")
	}
	first := reader.expression(0)
	if call, ok := first.(*Call); ok && reader.current().kind != "=" && reader.current().kind != "," {
		return &CallStatement{StatementNode: node, Call: call}
	}
	targets := []Expression{first}
	for reader.accept(",") {
		targets = append(targets, reader.expression(0))
	}
	for _, target := range targets {
		switch target.(type) {
		case *Name, *Index:
		default:
			reader.fail(target.Position(), "assignment requires a variable or table field")
		}
	}
	reader.expect("=")
	return &Assignment{StatementNode: node, Targets: targets, Values: reader.expressions()}
}

func (reader *parser) forLoop(node StatementNode) Statement {
	names := []string{reader.expect("name").text}
	if reader.accept("=") {
		loop := &NumericFor{StatementNode: node, Variable: names[0], Start: reader.expression(0)}
		reader.expect(",")
		loop.Limit = reader.expression(0)
		if reader.accept(",") {
			loop.Step = reader.expression(0)
		}
		reader.expect("do")
		loop.Body = reader.block()
		reader.expect("end")
		return loop
	}
	for reader.accept(",") {
		names = append(names, reader.expect("name").text)
	}
	reader.expect("in")
	loop := &GenericFor{StatementNode: node, Names: names, Values: reader.expressions()}
	reader.expect("do")
	loop.Body = reader.block()
	reader.expect("end")
	return loop
}
