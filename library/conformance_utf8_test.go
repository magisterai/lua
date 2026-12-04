package library

func init() {
	message := func(body string) string {
		return "local ok, message = pcall(function() " + body + " end); return message"
	}
	conformanceSources["utf8"] = []string{
		`return utf8.char(72, 228, 8364, 0x10FFFF), utf8.char(),
			utf8.char(0), #utf8.char(0x7FFFFFFF), utf8.char(65, 66, 67)`,
		`return ("%q"):format(utf8.char(0x80, 0x7FF, 0x800, 0xFFFF, 0x10000, 0x1FFFFF,
			0x200000, 0x3FFFFFF, 0x4000000))`,
		`return utf8.charpattern == "[\0-\x7F\xC2-\xFD][\x80-\xBF]*", #utf8.charpattern`,
		`return utf8.len("häß€"), utf8.len(""), utf8.len("abc", 2),
			utf8.len("abc", 4), utf8.len("abc", -1), utf8.len("häß", 2, 3)`,
		`return utf8.len("a\xffb"), utf8.len("\xe4"), utf8.len("ä", 2),
			utf8.len("\xed\xa0\x80"), utf8.len("\xed\xa0\x80", 1, -1, true)`,
		`return utf8.len("\xf4\x90\x80\x80"), utf8.len("\xf4\x90\x80\x80", 1, -1, true),
			utf8.len("\xc0\x80"), utf8.len("\xfe")`,
		`return utf8.len("abc", 1, 0), utf8.len("abc", 3, 2), utf8.len("häß", -2), utf8.len("abc", 1, -4)`,
		`return utf8.codepoint("häß€", 1, -1)`, `return utf8.codepoint("abc")`, `return utf8.codepoint("abc", 2)`,
		`return utf8.codepoint("abc", 2, 3)`, `return utf8.codepoint("abc", 3, 2)`, `return utf8.codepoint("häß", -2)`,
		`return utf8.codepoint("\u{7FFFFFFF}", 1, 1, true),
			utf8.codepoint("\u{D800}", 1, 1, true), utf8.codepoint("", 1, 0)`,
		`return utf8.offset("häß€", 1), utf8.offset("häß€", 2),
			utf8.offset("häß€", 3), utf8.offset("häß€", 4), utf8.offset("häß€", 5)`,
		`return utf8.offset("häß€", 6), utf8.offset("häß€", -1),
			utf8.offset("häß€", -2), utf8.offset("häß€", -5), utf8.offset("häß€", 0, 3)`,
		`return utf8.offset("häß€", 0), utf8.offset("häß€", 0, 5),
			utf8.offset("", 1), utf8.offset("", 0), utf8.offset("abc", 1, 4)`,
		`return utf8.offset("abc", 2, 2), utf8.offset("abc", -1, 3), utf8.offset("häß", 1, -2), utf8.offset("abc", 5)`,
		`local out = ""
			for position, code in utf8.codes("häß€") do out = out .. position .. ":" .. code .. " " end; return out`,
		`local out = ""; for position, code in utf8.codes("") do out = out .. "x" end; return out`,
		`local out = ""
			for p, c in utf8.codes("\u{200000}a", true) do out = out .. p .. ":" .. c .. " " end; return out`,
		`local f, s, i = utf8.codes("ab"); return type(f), s, i, f(s, i), f(s, 1), f(s, 2), f(s, -1)`,
		`local n = 0; for _, c in utf8.codes(("é"):rep(100)) do n = n + c end; return n`,
		`return utf8.len(utf8.char(72, 228, 8364)),
			utf8.codepoint(utf8.char(0x10FFFF)), ("häß"):match(utf8.charpattern)`,
		`local n = 0; for c in ("häß€x"):gmatch(utf8.charpattern) do n = n + #c end; return n`,
		message(`utf8.char(-1)`), message(`utf8.char(0x80000000)`),
		message(`utf8.char("x")`), message(`utf8.char(1, {})`),
		message(`utf8.len()`), message(`utf8.len("abc", 5)`),
		message(`utf8.len("abc", 0)`), message(`utf8.len("abc", 1, 4)`),
		message(`utf8.len("abc", {})`), message(`utf8.len({})`), message(`utf8.len("abc", -5)`),
		message(`utf8.codepoint("abc", 0)`), message(`utf8.codepoint("abc", 1, 4)`), message(`utf8.codepoint("\xff")`),
		message(`utf8.codepoint("\u{D800}")`), message(`utf8.codepoint("\xe4")`), message(`utf8.codepoint()`),
		message(`utf8.codepoint("ä", 2)`), message(`utf8.codepoint("abc", -5)`),
		message(`utf8.codepoint("\u{110000}")`),
		message(`utf8.offset("abc", 1, 5)`), message(`utf8.offset("abc", 1, 0)`), message(`utf8.offset("ä", 1, 2)`),
		message(`utf8.offset("ä", -1, 2)`), message(`utf8.offset()`),
		message(`utf8.offset("abc")`), message(`utf8.offset("abc", {})`),
		message(`utf8.offset("\x80", 1)`), message(`utf8.offset("a\x80", 0, 2)`),
		message(`for _ in utf8.codes("a\xffb") do end`), message(`for _ in utf8.codes("\x80") do end`),
		message(`for _ in utf8.codes("\u{D800}") do end`), message(`for _ in utf8.codes("ä\x80") do end`),
		message(`for _ in utf8.codes("a\xe4") do end`), message(`utf8.codes()`), message(`utf8.codes({})`),
		message(`for _ in utf8.codes("\u{200000}") do end`), message(`local char = utf8.char; char(-1)`),
	}
}
