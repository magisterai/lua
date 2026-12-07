package library

func init() {
	message := func(body string) string {
		return "local ok, message = pcall(function() " + body + " end); return message"
	}
	collect := `local function collect(...) local out = ""
			for index = 1, select("#", ...) do out = out .. "[" .. tostring((select(index, ...))) .. "]" end
			return out end
		`
	conformanceSources["patterns"] = []string{
		// find
		`return ("hello world"):find("wor"), ("hello world"):find("o"), ("hello world"):find("o", 6)`,
		`return ("hello"):find("l+"), ("hello"):find("xyz"),
			("hello"):find(""), ("hello"):find("", 10), ("hello"):find("", 6)`,
		`return ("a.b"):find(".", 1, true), ("a.b"):find("."),
			("a+b"):find("+", 1, true), ("abc"):find("b", -1), ("abc"):find("b", -2)`,
		`return ("hello"):find("(l)(l)"), ("hello"):find("()ll()"),
			("hello"):find("^h"), ("hello"):find("^e"), ("hello"):find("o$")`,
		`return ("  x  "):find("%s*x%s*"), ("abc123"):find("%d+"),
			("abc123"):find("%a+"), ("ABC"):find("%l"), ("abc"):find("%u")`,
		`return ("a\0b"):find("\0"), ("a\0b"):find("%z"),
			("a\0b"):find("b", 1, true), ("abc"):find("c", 100), ("abc"):find("a", -100)`,
		`return ("hello"):find("l", 1, false), ("hello"):find("h", 1, nil),
			("hello"):find("[el]+"), ("hello"):find("[^h]+")`,
		`return ("x = 10"):find("(%w+)%s*=%s*(%d+)"), ("abc"):find("b", 2.0), ("abc"):find("b", "2")`,
		// match
		`return ("hello world"):match("%w+"), ("hello world"):match("(%w+) (%w+)"),
			("hello"):match("xyz"), ("hello"):match("")`,
		`return ("key=value"):match("(%w+)=(%w+)"), ("2024-01-15"):match("(%d+)-(%d+)-(%d+)"), ("abc"):match("()b()")`,
		`return ("  trim  "):match("^%s*(.-)%s*$"), ("hello"):match(".-"),
			("hello"):match(".-l"), ("hello"):match(".*l")`,
		`return ("abc"):match("a?b?c?d?"), ("aaa"):match("a-"),
			("aaa"):match("a-$"), ("aaa"):match("^a*$"), ("aab"):match("a+b")`,
		`return ("THE (quick) fox"):match("%((%a+)%)"),
			("f(a(b)c)d"):match("%b()"), ("[[x]]"):match("%b[]"), ("x"):match("%b()")`,
		`return ("THE quick fox"):match("%f[%a]%a+"), ("hello world"):match("%f[%w]%w+%f[%W]"),
			("abc"):match("%f[%a]"), ("abc"):match("%f[%z]")`,
		`return ("ab"):find("%f[%a]b"), ("a b"):find("%f[%a]b"), ("ab"):gsub("%f[%a]", "^"), ("a1b"):gsub("%f[%d]", "^")`,
		`return ("0"):find("()%1"), ("ab"):match("()a%1"), ("ab"):gsub("()%1", "x")`,
		`return ("hello hello"):match("(%w+) %1"), ("abab"):match("(a)(b)%1%2"),
			("abc"):match("(a)%1"), ("aa"):match("(a*)%1")`,
		`return ("abc"):match("[a-c]+"), ("abc"):match("[^a-b]+"),
			("a-b"):match("[a%-]+"), ("a]b"):match("[]]"), ("a^b"):match("[%^]")`,
		`return ("abc"):match("[%a]+"), ("a1_"):match("[%w_]+"),
			("x.y"):match("[.]"), ("x-y"):match("[x-]+"), ("]"):match("[]]+")`,
		`return ("%d"):match("%%d"), ("a.b"):match("a%.b"),
			("a+b"):match("a%+b"), ("$x"):match("%$x"), ("^x"):match("%^x")`,
		`return ("abc"):match("a$c"), ("a$c"):match("a$c"), ("a^c"):match("a^c"), ("abc"):match("^(a)(b)(c)$")`,
		`return ("hello"):match("h(.)l"), ("hello"):match("()"),
			("hello"):match("()", 3), ("hello"):match("l", -2), ("hello"):match(".", 10)`,
		`return ("\n\t x"):match("%s+"), ("abc DEF"):match("%u+"),
			("0x1F"):match("%x+", 3), ("a,b"):match("%p"), ("a\1b"):match("%c")`,
		`return ("héllo"):match("%a+"), ("a b"):match("%S+"),
			("12ab"):match("%D+"), ("ab12"):match("%A+"), ("a_1"):match("%W")`,
		`return ("x"):match(".-"), (""):match(".*"), (""):match("^$"),
			("abc"):match("b-"), ("abc"):match("b-c"), ("ab"):match("a.-b")`,
		// every class against every character, alone and in a set, and the letters that name none.
		`local out = {}
			for class in ("acdglpsuwxzACDGLPSUWXZ"):gmatch(".") do
				local count, sum, inSet = 0, 0, 0
				for code = 0, 255 do
					local character = string.char(code)
					if character:find("%" .. class) then count, sum = count + 1, sum + code end
					if character:find("[%" .. class .. "]") then inSet = inSet + 1 end
				end
				out[#out + 1] = class .. count .. ":" .. sum .. ":" .. inSet
			end
			return table.concat(out, " ")`,
		`return ("q"):find("%q"), ("Q"):find("%q"), ("Q"):find("%Q"), ("b"):find("%B"), ("e"):find("%e"),
			("\200"):find("%\200"), ("@"):find("%~"), ("~"):find("%~"), ("{"):find("%["), ("["):find("%{")`,
		// a pattern that begins with a plain character is tried only where that character is.
		`return ("lorem ipsum dolor"):find("d%a+r"), ("abcabc"):find("c", 4), ("abc"):find("d%a"),
			("aXbXc"):find("X.", 3), ("xxab"):find("ab."), ("aab"):match("a+b"), ("abab"):find("b$"), ("ab"):find("a$")`,
		`return ("xyz"):find("a?y"), ("xyz"):find("a*z"), ("xyz"):find("a-z"), ("aaz"):match("a-z"),
			("xyz"):match("z?"), ("xyz"):find("y?z")`,
		`return ("a*b"):find("*b"), ("a+b"):find("+"), ("a-b"):find("-b"), ("a?b"):find("?b"), ("a^b"):find("a^"),
			("x^y"):match("^y"), ("x^y"):match(".^y"), ("a*b"):find("**"), ("a--b"):find("--"), ("a-b"):find("-?b")`,
		`return ("abc"):find("c", 3), ("abc"):find("c.", 3), ("abc"):find("a", 4), ("abc"):find("a.", 4),
			("abc"):match("c()", -1), (""):find("a%a"), ("a\0b\0c"):find("\0c"), ("a\0b"):match("b\0?")`,
		collect + `local out = ""; for s in ("a1 b2 a3 a"):gmatch("a%d") do out = out .. s .. ";" end; return out`,
		collect + `local out = ""; for s, p in ("xaxaxa"):gmatch("(a)()", 3) do out = out .. s .. p .. ";" end; return out`,
		collect + `local out = ""; for s in ("xyz"):gmatch("q.") do out = out .. s end; return out .. "none"`,
		`local it = ("ab"):gmatch("b"); return it(), it(), it()`,
		`return ("a1b22a333"):gsub("a%d+", "<%0>"), ("aaaa"):gsub("a", "b", 2), ("xyz"):gsub("q%a", "!"),
			("abcabc"):gsub("c", ""), ("abab"):gsub("b$", "!"), ("abab"):gsub("a", "%0%0", 1)`,
		`return ("k1 k2 j3"):gsub("k(%d)", function(digit) return digit + 1 end),
			("k1 k2 j3"):gsub("k%d", {k1 = "one", k2 = false}), ("k1 k2"):gsub("k", function() end),
			("x.y.z"):gsub(".%.", "<%0>"), ("aXbXc"):gsub("X", "%%")`,
		// three thousand patterns and subjects put together at random, each given to find, match,
		// gsub and gmatch. the results, and the messages of the patterns that are malformed, are
		// summed, so that one number stands for all of them.
		`local seed, sum = 1, 0
			local function random(limit)
				seed = (seed * 1103515245 + 12345) % 2147483648
				return (seed // 65536) % limit + 1
			end
			local pieces = { "a", "b", "c", "a", "b", "x", ".", "%a", "%d", "%s", "%w", "%A", "%.", "%%", "[ab]",
				"[^a]", "[a-c]", "(", ")", "()", "*", "+", "-", "?", "^", "$", "%b()", "%f[a]", "%1", " ", "1", "]",
				"[", "%", "(a)", "(b+)" }
			local letters = { "a", "b", "c", "x", " ", "1", "a", "b", "(", ")", ".", "^", "$", "-", "*" }
			local function build(list, length)
				local out = {}
				for index = 1, length do out[index] = list[random(#list)] end
				return table.concat(out)
			end
			local function add(...)
				for index = 1, select("#", ...) do
					local text = tostring((select(index, ...)))
					for position = 1, #text do sum = (sum * 31 + text:byte(position)) % 2147483647 end
					sum = (sum * 31 + 7) % 2147483647
				end
			end
			for _ = 1, 3000 do
				local subject, pattern = build(letters, random(12) - 1), build(pieces, random(4))
				local start = random(8) - 3
				add(pcall(string.find, subject, pattern, start))
				add(pcall(string.match, subject, pattern, start))
				add(pcall(string.gsub, subject, pattern, "<%0>"))
				add(pcall(string.gsub, subject, pattern, "#", random(3) - 1))
				add(pcall(function()
					local count = 0
					for first, second in string.gmatch(subject, pattern, start) do
						count = count + 1
						add(first, second)
						if count > 40 then break end
					end
					return count
				end))
			end
			return sum, seed`,
		// gmatch
		collect + `local out = "";
			for word in ("one two three"):gmatch("%a+") do out = out .. word .. ";" end; return out`,
		collect + `local out = "";
			for k, v in ("a=1, b=2"):gmatch("(%w+)=(%w+)") do out = out .. k .. v end; return out`,
		collect + `local out = ""; for p in ("abc"):gmatch("()") do out = out .. p end; return out`,
		// the iterator captures its subject and its pattern, under names that are empty.
		`local iterator = string.gmatch("x y", "%a")
			local first, subject = debug.getupvalue(iterator, 1)
			local second, pattern = debug.getupvalue(iterator, 2)
			return first, subject, second, pattern, debug.upvalueid(iterator, 1) ~= nil,
				debug.upvalueid(iterator, 1) ~= debug.upvalueid(iterator, 2), iterator(), iterator(), iterator()`,
		collect + `local out = ""; for s in ("abc"):gmatch("") do out = out .. "[" .. s .. "]" end; return out`,
		collect + `local out = ""; for s in ("abc"):gmatch(".-") do out = out .. "[" .. s .. "]" end; return out`,
		collect + `local out = "";
			for s in ("a,b,,c"):gmatch("([^,]*)") do out = out .. "[" .. s .. "]" end; return out`,
		collect + `local out = ""; for s in ("abc"):gmatch("%a", 2) do out = out .. s end; return out`,
		collect + `local out = ""; for s in ("abc"):gmatch("%a", -1) do out = out .. s end; return out`,
		collect + `local out = ""; for s in ("abc"):gmatch("%a", 10) do out = out .. s end; return out`,
		collect + `local out = ""; for s in ("^a^b"):gmatch("^%a") do out = out .. s end; return out`,
		`local it = ("a b"):gmatch("%a"); return it(), it(), it(), it()`,
		`local it = ("ab"):gmatch("(.)(.)"); return it()`, `return type(("x"):gmatch("x"))`,
		`local count = 0; for _ in (("x"):rep(500)):gmatch("x") do count = count + 1 end; return count`,
		// gsub
		`return ("hello world"):gsub("o", "0"), ("hello"):gsub("l", "L", 1),
			("hello"):gsub("x", "y"), ("hello"):gsub("", "-")`,
		`return ("hello world"):gsub("%w+", "<%0>"),
			("hello world"):gsub("(%w+) (%w+)", "%2 %1"), ("abc"):gsub("%w", "%%")`,
		`return ("abc"):gsub("b", {b = "B"}),
			("abc"):gsub("%w", {a = 1, c = false}), ("abc"):gsub("(b)(c)", {b = "X"})`,
		`return ("abc"):gsub("%w", function(c) return c:upper() end), ("abc"):gsub("b", function() end)`,
		`return ("abc"):gsub("(a)(b)", function(x, y) return y .. x end),
			("abc"):gsub("b", function() return false end)`,
		`return ("abc"):gsub("b", function() return 42 end), ("abc"):gsub("()", "%1"), ("abc"):gsub(".", "%0%0")`,
		`return ("hello"):gsub("l+", "L"), ("hello"):gsub("^h", "H"),
			("hello"):gsub("^e", "E"), ("hello"):gsub("o$", "O")`,
		`return ("a b c"):gsub(" ", "", 1), ("a b c"):gsub(" ", "", 0),
			("a b c"):gsub(" ", "", -1), ("a b c"):gsub(" ", "", 100)`,
		`return ("abc"):gsub("", "-"), ("abc"):gsub(".-", "-"),
			("abc"):gsub("b*", "-"), (""):gsub("", "x"), (""):gsub("x", "y")`,
		`return ("abc"):gsub("b", 5), ("abc"):gsub("b", 1.5), ("a.b"):gsub("%.", "%%"), ("x"):gsub("x", "%%%%")`,
		`return ("abc"):gsub("b", setmetatable({}, {__index = function(_, k) return k:upper() end}))`,
		`return ("hello world"):gsub("%s+", " "), ("  x  "):gsub("^%s+", ""),
			("CamelCase"):gsub("%u", function(c) return "_" .. c:lower() end)`,
		`local t = {}; ("a=1,b=2"):gsub("(%w+)=(%w+)", function(k, v) t[k] = v end); return t.a, t.b`,
		`return ("abc"):gsub("%w", "%0", 2), select("#", ("abc"):gsub("b", "x")), (("x"):rep(100)):gsub("x", "yy")`,
		`return ("$name is $age"):gsub("%$(%w+)", {name = "Lua", age = 30}), ("f(x)"):gsub("%b()", "[]")`,
		`return ("abc"):gsub("(b)", "%1%1"), ("abc"):gsub("b", "%0%0"),
			("a b"):gsub("(%w+)", "<%1>"), ("abc"):gsub("^", ">")`,
		// errors
		message(`("x"):find("%")`), message(`("x"):find("[a")`),
		message(`("x"):find("[")`), message(`("x"):find("%b")`),
		message(`("x"):find("%bx")`), message(`("x"):find("%f")`),
		message(`("x"):find("%fa")`), message(`("x"):find("(")`),
		message(`("x"):find(")")`), message(`("x"):find("(x")`),
		message(`("x"):find("%1")`), message(`("x"):find("(x)%2")`),
		message(`("x"):match("((((((((((((((((((((((((((((((((x))))))))))))))))))))))))))))))))")`),
		message(`("x"):match("(((((((((((((((((((((((((((((((((x)))))))))))))))))))))))))))))))))")`),
		message(`("x"):find("(()")`), message(`("x"):match("x(")`), message(`("xx"):match("(x)%0")`),
		message(`("x"):gsub("x", "%2")`), message(`("x"):gsub("x", "%")`), message(`("x"):gsub("x", "%a")`),
		message(`("x"):gsub("(x)", "%2")`), message(`("x"):gsub("x", function() return {} end)`),
		message(`("x"):gsub("x", {x = {}})`), message(`("x"):gsub("x", {x = true})`), message(`("x"):gsub("x")`),
		message(`("x"):gsub("x", true)`), message(`("x"):gsub("x", nil)`),
		message(`("x"):gsub()`), message(`string.gsub()`),
		message(`string.gsub("x", "x", "y", {})`),
		message(`string.gsub("x", "x", "y", 1.5)`), message(`string.gsub({}, "x", "y")`),
		message(`string.find()`), message(`string.find("x")`),
		message(`string.find("x", {})`), message(`string.find("x", "x", {})`),
		message(`string.find("x", "x", 1.5)`), message(`string.match()`), message(`string.match("x")`),
		message(`string.gmatch()`), message(`string.gmatch("x")`), message(`string.gmatch("x", {})`),
		message(`for _ in ("x"):gmatch("%") do end`), message(`for _ in ("x"):gmatch("(") do end`),
		message(`("x"):gsub("x", function() error("in callback", 0) end)`), message(`("x"):gsub("(", "y")`),
		message(`("x"):find("[%")`), message(`("x"):find("[%a")`),
		message(`("x"):find("%f[")`), message(`("x"):find("[]")`),
		message(`("x"):find("[^]")`), message(`("x"):match("x%")`), message(`("abc"):gsub("b", "%9")`),
		message(`local f = string.find; f("x", {})`),
		message(`local s = "x"; s:find({})`), message(`("x"):rep(1, 2, 3):find()`),
		`return pcall(string.find, "x", "%")`, `return pcall(string.gsub, "x", "x", true)`, `return pcall(string.match)`,
	}
}
