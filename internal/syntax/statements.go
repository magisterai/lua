package syntax

import "fmt"

// the parser asks for tokens as it needs them, so that of two errors in a chunk the one that
// comes first in the text is reported, whether the scanner or the parser finds it.
type parser struct {
	scanner lexer
	tokens  []token
	index   int
	depth   int
	// loops counts the loops around the statement being read, within its function.
	loops int
}

// loop reads the body of a loop.
func (reader *parser) loop() []Statement {
	reader.loops++
	defer func() { reader.loops-- }()
	return reader.block()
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
	reader := parser{scanner: lexer{source: source, line: 1, column: 1}}
	// one allocation for the tokens of most chunks. they are kept because a statement that
	// begins like an assignment is read twice.
	reader.tokens = make([]token, 0, len(source)/5+8)
	body = reader.block()
	reader.expect("eof")
	return body, nil
}

// token scans as far as index. the result points into storage that later scanning may replace,
// but never changes: a token is not written again once scanned.
func (reader *parser) token(index int) *token {
	for len(reader.tokens) <= index {
		reader.tokens = append(reader.tokens, reader.scanner.next())
	}
	return &reader.tokens[index]
}

func (reader *parser) current() *token { return reader.token(reader.index) }

func (reader *parser) take() *token {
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

// fail reports a syntax error at the current token, which the message names.
func (reader *parser) fail(message string) {
	current := reader.current()
	panic(&Error{At: Position{Offset: current.at.Offset, Line: int(current.line), Column: current.at.Column},
		Message: message + " near " + current.near(reader.scanner.source)})
}

// reject reports an error about what the program says rather than how it is written. such a
// message names no token.
func (reader *parser) reject(message string) {
	current := reader.current()
	panic(&Error{At: Position{Offset: current.at.Offset, Line: int(current.line), Column: current.at.Column},
		Message: message})
}

func expected(kind string) string {
	switch kind {
	case "name":
		return "<name> expected"
	case "eof":
		return "<eof> expected"
	}
	return "'" + kind + "' expected"
}

func (reader *parser) expect(kind string) *token {
	if reader.current().kind != kind {
		reader.fail(expected(kind))
	}
	return reader.take()
}

// closing expects the token that ends a construct, and says which construct when it began on
// another line.
func (reader *parser) closing(kind string, opener *token) {
	if reader.current().kind == kind {
		reader.take()
		return
	}
	if opener.line == reader.current().line {
		reader.fail(expected(kind))
	}
	reader.fail(fmt.Sprintf("'%s' expected (to close '%s' at line %d)", kind, opener.kind, opener.line))
}

func (reader *parser) enter() {
	reader.depth++
	if reader.depth > 200 {
		reader.reject("chunk has too many syntax levels")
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
			// whatever follows a return is for the enclosing construct to refuse.
			reader.accept(";")
			break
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
		if reader.current().kind == "function" {
			opener := reader.take()
			name := reader.expect("name")
			function := reader.function(opener)
			return &Local{StatementNode: node, Names: []string{name.text}, Values: []Expression{function}, Recursive: true}
		}
		names, attributes := reader.attributedNames(true)
		var values []Expression
		if reader.accept("=") {
			values = reader.expressions()
		}
		return &Local{StatementNode: node, Names: names, Attributes: attributes, Values: values}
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
		reader.closing("end", current)
		return &Block{StatementNode: node, Body: body}
	case "while":
		reader.take()
		condition := reader.expression(0)
		reader.expect("do")
		body := reader.loop()
		reader.closing("end", current)
		return &While{StatementNode: node, Condition: condition, Body: body}
	case "repeat":
		reader.take()
		body := reader.loop()
		reader.closing("until", current)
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
		reader.closing("end", current)
		return statement
	case "break":
		if reader.loops == 0 {
			reader.fail("break outside loop")
		}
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
		function := reader.function(current)
		if method {
			function.Parameters = append([]string{"self"}, function.Parameters...)
		}
		return &Assignment{StatementNode: node, Targets: []Expression{target}, Values: []Expression{function}}
	case "for":
		reader.take()
		return reader.forLoop(node, current)
	case "name":
		// like the reference implementation's compatibility mode, "global" is an ordinary name
		// except where it can only begin a declaration.
		following := reader.token(reader.index + 1).kind
		if current.text == "global" && (following == "name" || following == "<" || following == "*" ||
			following == "function") {
			reader.take()
			return reader.global(node)
		}
	case "goto":
		reader.take()
		return &Goto{StatementNode: node, Label: reader.expect("name").text}
	case "::":
		reader.take()
		name := reader.expect("name").text
		reader.expect("::")
		return &Label{StatementNode: node, Name: name}
	}
	first := reader.suffixed()
	if reader.current().kind != "=" && reader.current().kind != "," {
		call, called := first.(*Call)
		if !called {
			reader.fail("syntax error")
		}
		return &CallStatement{StatementNode: node, Call: call}
	}
	targets := []Expression{reader.variable(first)}
	for reader.accept(",") {
		targets = append(targets, reader.variable(reader.suffixed()))
	}
	reader.expect("=")
	return &Assignment{StatementNode: node, Targets: targets, Values: reader.expressions()}
}

// variable checks that an expression can be assigned to.
func (reader *parser) variable(target Expression) Expression {
	switch target.(type) {
	case *Name, *Index:
	default:
		reader.fail("syntax error")
	}
	return target
}

func (reader *parser) attribute() string {
	if !reader.accept("<") {
		return ""
	}
	name := reader.expect("name")
	reader.expect(">")
	if name.text != "const" && name.text != "close" {
		reader.reject("unknown attribute '" + name.text + "'")
	}
	return name.text
}

// attributedNames reads a name list in which an attribute may precede the list, applying to
// every name, and may follow any name. only a local list may hold a to-be-closed variable, and
// only one.
func (reader *parser) attributedNames(local bool) (names, attributes []string) {
	shared, closing := reader.attribute(), 0
	for {
		name := reader.expect("name")
		attribute := reader.attribute()
		if attribute == "" {
			attribute = shared
		}
		if attribute == "close" {
			if !local {
				reader.reject("global variables cannot be to-be-closed")
			}
			if closing++; closing > 1 {
				reader.reject("multiple to-be-closed variables in local list")
			}
		}
		names, attributes = append(names, name.text), append(attributes, attribute)
		if !reader.accept(",") {
			return names, attributes
		}
	}
}

func (reader *parser) global(node StatementNode) Statement {
	if reader.current().kind == "function" {
		opener := reader.take()
		name := reader.expect("name")
		function := reader.function(opener)
		return &Global{StatementNode: node, Names: []string{name.text}, Attributes: []string{""},
			Values: []Expression{function}, Initialized: true}
	}
	position := reader.index
	attribute := reader.attribute()
	if reader.accept("*") {
		if attribute == "close" {
			reader.reject("global variables cannot be to-be-closed")
		}
		return &Global{StatementNode: node, Attributes: []string{attribute}, Collective: true}
	}
	reader.index = position
	statement := &Global{StatementNode: node}
	statement.Names, statement.Attributes = reader.attributedNames(false)
	if reader.accept("=") {
		statement.Values, statement.Initialized = reader.expressions(), true
	}
	return statement
}

func (reader *parser) forLoop(node StatementNode, opener *token) Statement {
	names := []string{reader.expect("name").text}
	if reader.accept("=") {
		loop := &NumericFor{StatementNode: node, Variable: names[0], Start: reader.expression(0)}
		reader.expect(",")
		loop.Limit = reader.expression(0)
		if reader.accept(",") {
			loop.Step = reader.expression(0)
		}
		reader.expect("do")
		loop.Body = reader.loop()
		reader.closing("end", opener)
		return loop
	}
	if kind := reader.current().kind; kind != "," && kind != "in" {
		reader.fail("'=' or 'in' expected")
	}
	for reader.accept(",") {
		names = append(names, reader.expect("name").text)
	}
	reader.expect("in")
	loop := &GenericFor{StatementNode: node, Names: names, Values: reader.expressions()}
	reader.expect("do")
	loop.Body = reader.loop()
	reader.closing("end", opener)
	return loop
}
