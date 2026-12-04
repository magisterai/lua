package syntax

// tokenKind identifies a token. every keyword and every symbol is a kind of its own.
type tokenKind uint8

const (
	tokenEnd tokenKind = iota
	tokenName
	tokenNumber
	tokenString
	// tokenOther is a byte that begins no token of the language. its text is that byte.
	tokenOther

	keywordAnd
	keywordBreak
	keywordDo
	keywordElse
	keywordElseif
	keywordEnd
	keywordFalse
	keywordFor
	keywordFunction
	keywordGoto
	keywordIf
	keywordIn
	keywordLocal
	keywordNil
	keywordNot
	keywordOr
	keywordRepeat
	keywordReturn
	keywordThen
	keywordTrue
	keywordUntil
	keywordWhile

	symbolPlus
	symbolMinus
	symbolStar
	symbolSlash
	symbolDoubleSlash
	symbolPercent
	symbolCaret
	symbolHash
	symbolAmpersand
	symbolTilde
	symbolBar
	symbolShiftLeft
	symbolShiftRight
	symbolEqual
	symbolNotEqual
	symbolLessEqual
	symbolGreaterEqual
	symbolLess
	symbolGreater
	symbolAssign
	symbolLeftParenthesis
	symbolRightParenthesis
	symbolLeftBrace
	symbolRightBrace
	symbolLeftBracket
	symbolRightBracket
	symbolDoubleColon
	symbolSemicolon
	symbolColon
	symbolComma
	symbolDot
	symbolConcatenate
	symbolEllipsis

	tokenKindCount
)

// spellings holds each keyword and symbol as it is written, which is also how a message names it.
var spellings = [tokenKindCount]string{
	keywordAnd: "and", keywordBreak: "break", keywordDo: "do", keywordElse: "else", keywordElseif: "elseif",
	keywordEnd: "end", keywordFalse: "false", keywordFor: "for", keywordFunction: "function", keywordGoto: "goto",
	keywordIf: "if", keywordIn: "in", keywordLocal: "local", keywordNil: "nil", keywordNot: "not", keywordOr: "or",
	keywordRepeat: "repeat", keywordReturn: "return", keywordThen: "then", keywordTrue: "true",
	keywordUntil: "until", keywordWhile: "while", symbolPlus: "+", symbolMinus: "-", symbolStar: "*",
	symbolSlash: "/", symbolDoubleSlash: "//", symbolPercent: "%", symbolCaret: "^", symbolHash: "#",
	symbolAmpersand: "&", symbolTilde: "~", symbolBar: "|", symbolShiftLeft: "<<", symbolShiftRight: ">>",
	symbolEqual: "==", symbolNotEqual: "~=", symbolLessEqual: "<=", symbolGreaterEqual: ">=", symbolLess: "<",
	symbolGreater: ">", symbolAssign: "=", symbolLeftParenthesis: "(", symbolRightParenthesis: ")",
	symbolLeftBrace: "{", symbolRightBrace: "}", symbolLeftBracket: "[", symbolRightBracket: "]",
	symbolDoubleColon: "::", symbolSemicolon: ";", symbolColon: ":", symbolComma: ",", symbolDot: ".",
	symbolConcatenate: "..", symbolEllipsis: "...",
}

// keyword is the kind of a word: a keyword, or a name.
func keyword(text string) tokenKind {
	switch text {
	case "and":
		return keywordAnd
	case "break":
		return keywordBreak
	case "do":
		return keywordDo
	case "else":
		return keywordElse
	case "elseif":
		return keywordElseif
	case "end":
		return keywordEnd
	case "false":
		return keywordFalse
	case "for":
		return keywordFor
	case "function":
		return keywordFunction
	case "goto":
		return keywordGoto
	case "if":
		return keywordIf
	case "in":
		return keywordIn
	case "local":
		return keywordLocal
	case "nil":
		return keywordNil
	case "not":
		return keywordNot
	case "or":
		return keywordOr
	case "repeat":
		return keywordRepeat
	case "return":
		return keywordReturn
	case "then":
		return keywordThen
	case "true":
		return keywordTrue
	case "until":
		return keywordUntil
	case "while":
		return keywordWhile
	}
	return tokenName
}

// longSymbols are the symbols of more than one character, each before any that it begins with.
var longSymbols = [...]tokenKind{
	symbolEllipsis, symbolConcatenate, symbolDoubleSlash, symbolEqual, symbolNotEqual, symbolLessEqual,
	symbolGreaterEqual, symbolShiftLeft, symbolShiftRight, symbolDoubleColon,
}

// singleSymbols is the symbol each byte is on its own, or tokenEnd for a byte that is none.
var singleSymbols = func() (table [256]tokenKind) {
	for kind := symbolPlus; kind < tokenKindCount; kind++ {
		if spelling := spellings[kind]; len(spelling) == 1 {
			table[spelling[0]] = kind
		}
	}
	return table
}()
