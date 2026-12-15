package syntax

import (
	"fmt"
	"strconv"
)

// the parser needs the previous token's position and one token beyond the current one
// to distinguish a global declaration or a named table field. scan only on demand so a
// later error from the lexer cannot hide an earlier syntax error.
type parser struct {
	scanner lexer
	pending [2]token
	count   int
	// a multiline token starts at previous and ends on lastLine.
	previous Position
	lastLine int32
	depth    int
	// loops counts the loops around the statement being read, within its function.
	loops int
	// variables counts the local variables in scope in the function being read, which began on
	// functionLine, or is the chunk when that is zero.
	variables    int
	functionLine int
}

// maximumVariables is the reference's limit on the local variables of a function in scope at
// once. the registers would hold a few more, and a program that is to run there has no more.
const maximumVariables = 200

// declare counts variables that come into scope, until the block being read ends. the count is
// the reference's but for constants: there a constant that the compiler can replace with its
// value takes no place, and here no constant is counted, so nothing the reference accepts is
// refused.
func (reader *parser) declare(count int) {
	if reader.variables += count; reader.variables > maximumVariables {
		where := "main function"
		if reader.functionLine != 0 {
			where = "function at line " + strconv.Itoa(reader.functionLine)
		}
		reader.fail("too many local variables (limit is " + strconv.Itoa(maximumVariables) + ") in " + where)
	}
}

// loop reads the body of a loop.
func (reader *parser) loop() []Statement {
	reader.loops++
	defer func() { reader.loops-- }()
	return reader.block()
}

// loopWith reads the body of a for loop, which has count variables of its own.
func (reader *parser) loopWith(count int) []Statement {
	variables := reader.variables
	defer func() { reader.variables = variables }()
	reader.declare(count)
	return reader.loop()
}

// MaximumSourceBytes is the most source one chunk may be: what a string may be. a host bounds
// the source it compiles by what it expects of it, and what a script loads has a limit of its
// own.
const MaximumSourceBytes = 1 << 30

// Parse returns a bounded syntax tree: the chunk as the variadic function it is. Only deliberate
// syntax failures are recovered.
func Parse(source string) (chunk *Function, err error) {
	defer func() {
		if failure := recover(); failure != nil {
			if syntaxError, ok := failure.(*Error); ok {
				chunk, err = nil, syntaxError
			} else {
				panic(failure)
			}
		}
	}()
	if len(source) > MaximumSourceBytes {
		return nil, &Error{At: Position{Line: 1, Column: 1}, Message: "source exceeds 1 GiB limit"}
	}
	reader := parser{scanner: lexer{source: source, line: 1, column: 1}}
	chunk = &Function{Variadic: true}
	chunk.Body = reader.block()
	// a chunk ends at its last token, not after the lines that may follow it.
	chunk.End = reader.previous
	if chunk.End.Line == 0 {
		chunk.End = Position{Line: 1, Column: 1}
	}
	reader.expect(tokenEnd)
	return chunk, nil
}

func (reader *parser) scan() {
	reader.pending[reader.count] = reader.scanner.next()
	reader.count++
}

// return tokens by value. an opening token can outlive the entire body it opens.
func (reader *parser) current() token {
	if reader.count == 0 {
		reader.scan()
	}
	return reader.pending[0]
}

func (reader *parser) following() tokenKind {
	for reader.count < len(reader.pending) {
		reader.scan()
	}
	return reader.pending[1].kind
}

// last is the position of the last token read, or of the first token when none has been.
func (reader *parser) last() Position {
	if reader.lastLine == 0 {
		return reader.current().reported()
	}
	position := reader.previous
	position.Line = reader.lastLine
	return position
}

// bound records where an expression that has just been read ends.
func (reader *parser) bound(expression Expression) Expression {
	expression.bound(reader.last(), reader.current().reported())
	return expression
}

func (reader *parser) take() token {
	current := reader.current()
	if current.kind != tokenEnd {
		reader.previous, reader.lastLine = current.at, current.line
		reader.count--
		if reader.count != 0 {
			reader.pending[0] = reader.pending[1]
			reader.pending[1].text = ""
		}
	}
	return current
}

func (reader *parser) accept(kind tokenKind) bool {
	if reader.current().kind != kind {
		return false
	}
	reader.take()
	return true
}

// fail reports a syntax error at the current token, which the message names.
func (reader *parser) fail(message string) {
	current := reader.current()
	panic(&Error{At: Position{Offset: current.at.Offset, Line: current.line, Column: current.at.Column},
		Message: message + " near " + current.near(reader.scanner.source)})
}

// reject reports an error about what the program says rather than how it is written. such a
// message names no token.
func (reader *parser) reject(message string) {
	current := reader.current()
	panic(&Error{At: Position{Offset: current.at.Offset, Line: current.line, Column: current.at.Column},
		Message: message})
}

// rejectMeaning reports an error about what was read, not about the token that comes next: its
// line is that of the last token read, as the reference's is.
func (reader *parser) rejectMeaning(message string) {
	panic(&Error{At: reader.last(), Message: message})
}

func expected(kind tokenKind) string {
	switch kind {
	case tokenName:
		return "<name> expected"
	case tokenEnd:
		return "<eof> expected"
	}
	return "'" + spellings[kind] + "' expected"
}

func (reader *parser) expect(kind tokenKind) token {
	if reader.current().kind != kind {
		reader.fail(expected(kind))
	}
	return reader.take()
}

// closing expects the token that ends a construct, and says which construct when it began on
// another line.
func (reader *parser) closing(kind tokenKind, opener token) {
	if reader.current().kind == kind {
		reader.take()
		return
	}
	if opener.line == reader.current().line {
		reader.fail(expected(kind))
	}
	reader.fail(fmt.Sprintf("'%s' expected (to close '%s' at line %d)", spellings[kind], spellings[opener.kind],
		opener.line))
}

func (reader *parser) enter() {
	reader.depth++
	if reader.depth > 200 {
		reader.reject("chunk has too many syntax levels")
	}
}

func blockEnd(kind tokenKind) bool {
	switch kind {
	case tokenEnd, keywordEnd, keywordElse, keywordElseif, keywordUntil:
		return true
	}
	return false
}

func (reader *parser) block() []Statement {
	reader.enter()
	variables := reader.variables
	defer func() { reader.depth, reader.variables = reader.depth-1, variables }()
	var statements []Statement
	for !blockEnd(reader.current().kind) {
		if reader.accept(symbolSemicolon) {
			continue
		}
		statement := reader.statement()
		statement.bound(reader.last())
		statements = append(statements, statement)
		if _, returned := statement.(*Return); returned {
			// whatever follows a return is for the enclosing construct to refuse.
			reader.accept(symbolSemicolon)
			break
		}
	}
	return statements
}

func (reader *parser) statement() Statement {
	current := reader.current()
	node := StatementNode{At: current.at}
	switch current.kind {
	case keywordLocal:
		reader.take()
		if reader.current().kind == keywordFunction {
			opener := reader.take()
			name := reader.expect(tokenName)
			reader.declare(1)
			function := reader.function(opener)
			return &Local{StatementNode: node, Names: []string{name.text}, Values: []Expression{function}, Recursive: true}
		}
		names, attributes := reader.attributedNames(true, reader.attribute())
		var values []Expression
		if reader.accept(symbolAssign) {
			values = reader.expressions()
		}
		declared := 0
		for _, attribute := range attributes {
			if attribute != Constant {
				declared++
			}
		}
		reader.declare(declared)
		return &Local{StatementNode: node, Names: names, Attributes: attributes, Values: values}
	case keywordReturn:
		reader.take()
		var values []Expression
		if !blockEnd(reader.current().kind) && reader.current().kind != symbolSemicolon {
			values = reader.expressions()
		}
		return &Return{StatementNode: node, Values: values}
	case keywordDo:
		reader.take()
		body := reader.block()
		reader.closing(keywordEnd, current)
		return &Block{StatementNode: node, Body: body}
	case keywordWhile:
		reader.take()
		condition := reader.expression(0)
		reader.expect(keywordDo)
		body := reader.loop()
		reader.closing(keywordEnd, current)
		return &While{StatementNode: node, Condition: condition, Body: body}
	case keywordRepeat:
		reader.take()
		body := reader.loop()
		reader.closing(keywordUntil, current)
		return &Repeat{StatementNode: node, Body: body, Condition: reader.expression(0)}
	case keywordIf:
		reader.take()
		statement := &If{StatementNode: node}
		for {
			condition := reader.expression(0)
			then := reader.expect(keywordThen).reported()
			statement.Branches = append(statement.Branches, Branch{Condition: condition, Body: reader.block(), Then: then})
			if !reader.accept(keywordElseif) {
				break
			}
		}
		if reader.accept(keywordElse) {
			statement.Else = reader.block()
		}
		reader.closing(keywordEnd, current)
		return statement
	case keywordBreak:
		if reader.loops == 0 {
			reader.fail("break outside loop")
		}
		reader.take()
		return &Break{StatementNode: node}
	case keywordFunction:
		reader.take()
		name := reader.expect(tokenName)
		var target Expression = &Name{ExpressionNode: ExpressionNode{At: name.at}, Text: name.text}
		for reader.accept(symbolDot) {
			field := reader.expect(tokenName)
			target = &Index{ExpressionNode: ExpressionNode{At: field.at}, Table: target,
				Key: &Literal{ExpressionNode: ExpressionNode{At: field.at}, Kind: StringLiteral, Text: field.text}}
		}
		method := reader.accept(symbolColon)
		if method {
			field := reader.expect(tokenName)
			target = &Index{ExpressionNode: ExpressionNode{At: field.at}, Table: target,
				Key: &Literal{ExpressionNode: ExpressionNode{At: field.at}, Kind: StringLiteral, Text: field.text}}
		}
		function := reader.function(current)
		if method {
			function.Parameters = append([]string{"self"}, function.Parameters...)
		}
		return &Assignment{StatementNode: node, Targets: []Expression{target}, Values: []Expression{function},
			Definition: true}
	case keywordFor:
		reader.take()
		return reader.forLoop(node, current)
	case tokenName:
		// like the reference implementation's compatibility mode, "global" is an ordinary name
		// except where it can only begin a declaration.
		if current.text == "global" {
			switch reader.following() {
			case tokenName, symbolLess, symbolStar, keywordFunction:
				reader.take()
				return reader.global(node)
			}
		}
	case keywordGoto:
		reader.take()
		return &Goto{StatementNode: node, Label: reader.expect(tokenName).text}
	case symbolDoubleColon:
		reader.take()
		name := reader.expect(tokenName).text
		reader.expect(symbolDoubleColon)
		return &Label{StatementNode: node, Name: name}
	}
	first := reader.suffixed()
	if reader.current().kind != symbolAssign && reader.current().kind != symbolComma {
		call, called := first.(*Call)
		if !called {
			reader.fail("syntax error")
		}
		return &CallStatement{StatementNode: node, Call: call}
	}
	targets := []Expression{reader.variable(first)}
	for reader.accept(symbolComma) {
		targets = append(targets, reader.variable(reader.suffixed()))
	}
	reader.expect(symbolAssign)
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

func (reader *parser) attribute() Attribute {
	if !reader.accept(symbolLess) {
		return NoAttribute
	}
	name := reader.expect(tokenName)
	reader.expect(symbolGreater)
	switch name.text {
	case "const":
		return Constant
	case "close":
		return ToBeClosed
	}
	reader.rejectMeaning("unknown attribute '" + name.text + "'")
	return NoAttribute
}

// attributedNames reads a name list in which an attribute may precede the list, applying to
// every name, and may follow any name. only a local list may hold a to-be-closed variable, and
// only one.
func (reader *parser) attributedNames(local bool, shared Attribute) (names []string, attributes []Attribute) {
	closing := 0
	for {
		name := reader.expect(tokenName)
		attribute := reader.attribute()
		if attribute == NoAttribute {
			attribute = shared
		}
		if attribute == ToBeClosed {
			if !local {
				reader.rejectMeaning("global variables cannot be to-be-closed")
			}
			if closing++; closing > 1 {
				reader.rejectMeaning("multiple to-be-closed variables in local list")
			}
		}
		names, attributes = append(names, name.text), append(attributes, attribute)
		if !reader.accept(symbolComma) {
			return names, attributes
		}
	}
}

func (reader *parser) global(node StatementNode) Statement {
	if reader.current().kind == keywordFunction {
		opener := reader.take()
		name := reader.expect(tokenName)
		function := reader.function(opener)
		return &Global{StatementNode: node, Names: []string{name.text}, Attributes: []Attribute{NoAttribute},
			Values: []Expression{function}, Initialized: true}
	}
	attribute := reader.attribute()
	if reader.accept(symbolStar) {
		if attribute == ToBeClosed {
			reader.rejectMeaning("global variables cannot be to-be-closed")
		}
		return &Global{StatementNode: node, Attributes: []Attribute{attribute}, Collective: true}
	}
	statement := &Global{StatementNode: node}
	statement.Names, statement.Attributes = reader.attributedNames(false, attribute)
	if reader.accept(symbolAssign) {
		statement.Values, statement.Initialized = reader.expressions(), true
	}
	return statement
}

func (reader *parser) forLoop(node StatementNode, opener token) Statement {
	names := []string{reader.expect(tokenName).text}
	if reader.accept(symbolAssign) {
		loop := &NumericFor{StatementNode: node, Variable: names[0], Start: reader.expression(0)}
		reader.expect(symbolComma)
		loop.Limit = reader.expression(0)
		if reader.accept(symbolComma) {
			loop.Step = reader.expression(0)
		}
		loop.Do = reader.expect(keywordDo).reported()
		// the loop's variable and the two hidden ones that count it.
		loop.Body = reader.loopWith(3)
		reader.closing(keywordEnd, opener)
		return loop
	}
	if kind := reader.current().kind; kind != symbolComma && kind != keywordIn {
		reader.fail("'=' or 'in' expected")
	}
	for reader.accept(symbolComma) {
		names = append(names, reader.expect(tokenName).text)
	}
	reader.expect(keywordIn)
	loop := &GenericFor{StatementNode: node, Names: names, Values: reader.expressions()}
	loop.Do = reader.expect(keywordDo).reported()
	loop.Body = reader.loopWith(3 + len(names))
	reader.closing(keywordEnd, opener)
	return loop
}
