package library

func init() {
	message := func(body string) string {
		return "local ok, message = pcall(function() " + body + " end); return message"
	}
	conformanceSources["strings"] = []string{
		`return string.len("abc"), ("abc"):len(), #"abc", string.len(""), string.len("a\0b"), string.len(123)`,
		`return string.sub("hello", 2, 4), ("hello"):sub(-3), ("hello"):sub(2), ("hello"):sub(0), ("hello"):sub(10)`,
		`return ("hello"):sub(-100, 2), ("hello"):sub(3, 2), ("hello"):sub(2,
			-2), ("hello"):sub(-2, -1), ("hello"):sub(1, 0)`,
		`return ("hello"):sub(1, 100), ("hello"):sub(5, 5), ("hello"):sub(6),
			("hello"):sub(-5, -5), ("hello"):sub(2.0, "4")`,
		`return ("hello"):sub(math and 1 or 1, -1), (12345):sub(2,
			3), string.sub(12345, 2), ("x"):sub(1, 1):sub(1, 1)`,
		`local m = -9223372036854775807 - 1; return ("hello"):sub(m,
			m), ("hello"):sub(m, -m - 1), ("hello"):sub(-m - 1)`,
		`return string.upper("aBc1é"), string.lower("aBc1É"), string.reverse("abc"),
			string.reverse(""), ("x"):upper():lower()`,
		`return string.rep("ab", 3), string.rep("ab", 3, ","), string.rep("x",
			0), string.rep("x", -1), string.rep("", 5)`,
		`return string.rep("ab", 1, ","), string.rep("ab", 2, ""),
			("-"):rep(3), string.rep("x", "2"), string.rep(1, 2)`,
		`return #string.rep("x", 1000), #string.rep("ab", 1000, "--"), string.rep("x", 1.0), #string.rep("", 1e9)`,
		`return string.byte("A"), string.byte("abc", 2), string.byte("abc", 1, -1)`, `return string.byte("abc", 10)`,
		`return string.byte("abc", -1), string.byte("abc", 0), string.byte("", 1), string.byte("abc", 2, 1)`,
		`return select("#", string.byte("abc", 1, 3)), select("#", string.byte("")), ("\255\0"):byte(1, 2)`,
		`return select("#", string.byte(string.rep("x", 300), 1, -1))`,
		`return string.char(72, 105), string.char(), string.char(0, 255) == "\0\255",
			string.char("65"), #string.char(1, 2, 3)`,
		`return ("%d %5d %-5d| %05d %+d"):format(42, 42, 42, 42, 42), ("% d|%.3d|%5.3d|%-5.3d|"):format(5, 5, 5, 5)`,
		`return ("%d %d %d"):format(-1, 0, 9223372036854775807), ("%i"):format(-5),
			("%d"):format("10"), ("%d"):format(3.0)`,
		`return ("%x %X %o %#x %#X %#o %x"):format(255, 255, 8, 255, 255, 8, -1), ("%#x %#o %x"):format(0, 0, 0)`,
		`return ("%5x|%-5x|%05x|%.4x"):format(255, 255, 255, 255), ("%u %u"):format(5, -1)`,
		`return ("%c%c%c"):format(76, 117, 97), ("%3c|%-3c|"):format(65, 66), ("%c"):format(0) == "\0"`,
		`return ("%s %s %s %s"):format(nil, true, 1.5, "s"), ("%10s|%-10s|%.2s|%5.1s|"):format("a",
			"b", "xyz", "pq")`,
		`return ("%s"):format(setmetatable({}, {__tostring = function() return "TS" end})), ("%s|%s"):format(1, 2.0)`,
		`return ("%.0s|%s"):format("abc", "a\0b") == "|a\0b", ("%5s"):format(string.rep("x",
			120)) == string.rep("x", 120)`,
		`return ("%5.2f|%e|%g|%.3f|%.0f|%5.1f|%-8.3f|"):format(3.14159, 12345.678, 0.0001, 1/3, 2.5, 3.14159, 2.5)`,
		`return ("%g %g %g %g %g %g %g"):format(1e20, 0.1, 100, 1e-5, 123456789, 1e15, 0.00001234)`,
		`return ("%g %g %g|%f %f|%e"):format(1/0, -1/0, 100.0, 1/0, -1/0, 1/0),
			("%5.1f|%+.2e|%G|%E"):format(1.25, 12345.6789, 1e-10, 1.5)`,
		`return ("%+g|% g|%05.1f|%+5d|%.10g|%.14g"):format(1.5, 1.5, 2.5,
			3, 0.1, 0.1), ("%f"):format(5), ("%.2f"):format("1.5")`,
		`return ("%a %A %a %a"):format(1.5, 0.1, 1.0, 0.0), ("%.2a|%10a|"):format(1.0, 1.0)`,
		`return ("%q"):format("q\n\0x\"\\\r1"), ("%q"):format(1/3), ("%q"):format(10),
			("%q"):format(-9223372036854775807 - 1)`,
		`return ("%q %q %q %q %q %q"):format(1/0, -1/0, nil, true, false, 2^63), ("%q"):format("\0001\t\127é")`,
		`return ("%%"):format(), ("100%%"):format(), ("a%%b%sc"):format("X"),
			("%s%s%s"):format(1, 2, 3), (""):format()`,
		`return #("%99d"):format(1), #("%-99d"):format(1), #("%.99f"):format(1), #("%99.99f"):format(1)`,
		`return getmetatable("").__index == string, getmetatable("x") == getmetatable("y"), ("x").len == string.len`,
		`return ("abc").nope, ("abc")[1], #getmetatable("").__index.format("%d", 1), type(string.format)`,
		`local s = "hello"; return s:len(), s:upper():lower(), s:rep(2):sub(-3), ("x"):rep(3):len()`,
		// each of these puts the string metatable back: the reference's result encoder uses it.
		`local meta = getmetatable(""); local before = ("x"):len(); meta.__index = {len = function() return 99 end}
			local changed, missing = ("x"):len(), ("x").upper; meta.__index = string
			return before, changed, missing, ("x"):len()`,
		`local meta = getmetatable(""); local before = ("x"):len()
			for index = 1, 40 do meta["key" .. index] = index end
			local grown = ("abc"):len(); meta.__index = nil
			local ok = pcall(function() return ("x"):len() end); meta.__index = string
			return before, grown, ok, ("x"):len()`,
		`local meta = getmetatable(""); local count = 0
			meta.__index = function(text, key) count = count + 1; return string[key] end
			local length, upper = ("x"):len(), ("abc"):upper(); meta.__index = string
			return length, upper, count`,
		`local meta = getmetatable(""); local before = ("ab"):rep(2)
			meta.__index = setmetatable({}, {__index = string})
			local after, missing = ("ab"):rep(2), ("x").missing; meta.__index = string
			return before, after, missing`,
		`local function wrap(letter) return (letter:upper():gsub("%u", "<%0>")) end
			local first = ("a b c"):gsub("%a", wrap); local second = ("d e"):gsub("%a", wrap)
			local third = ("xy"):gsub(".", function(c) return (("q" .. c):gsub("q", wrap)) end)
			return first, second, third`,
		`return ("k1=v1;k2=v2"):gsub("(%w+)=(%w+)", function(k, v) return k:match("%d") .. v:find("%d") end)`,
		`local out = ""
			for word in ("ab cd"):gmatch("%a+") do
				for letter in word:gmatch("%a") do out = out .. letter:upper() end
				out = out .. "|"
			end
			return out`,
		`return ("10" + 5), ("3" * "4"), 10 .. 20, ("5"):rep(3) + 1, #tostring(12)`,
		message(`string.sub()`), message(`string.sub("x")`),
		message(`string.sub("x", {})`), message(`string.sub({}, 1)`),
		message(`string.sub("x", 1.5)`), message(`string.sub("x", "a")`), message(`string.sub("x", 1, {})`),
		message(`("x"):sub()`), message(`("x"):sub({})`), message(`local s = "x"; s:sub(1, {})`),
		message(`local sub = string.sub; sub()`), message(`local t = {f = string.sub}; t.f()`),
		message(`local t = {f = string.sub}; t:f()`), message(`local t = {f = string.rep}; t:f()`),
		message(`string.len()`), message(`string.len({})`), message(`string.len(nil)`), message(`string.len(true)`),
		message(`string.upper()`), message(`string.lower({})`), message(`string.reverse()`), message(`string.rep()`),
		message(`string.rep("x")`), message(`string.rep("x", {})`), message(`string.rep("x", 1.5)`),
		message(`string.rep("x", "a")`), message(`string.rep("x", 1, {})`),
		message(`("x"):rep()`), message(`("x"):rep({})`),
		message(`string.rep("x", 1 << 62)`), message(`string.rep("xx", 1 << 62)`),
		message(`string.byte()`), message(`string.byte("x", {})`),
		message(`string.byte("x", 1, {})`), message(`string.byte({})`),
		message(`string.char(256)`), message(`string.char(-1)`),
		message(`string.char("x")`), message(`string.char(1, 2, 999)`),
		message(`string.char(1.5)`), message(`string.char({})`),
		message(`string.format()`), message(`string.format({})`),
		message(`string.format("%d")`), message(`string.format("%d", 1.5)`),
		message(`string.format("%d", "x")`), message(`string.format("%d", {})`), message(`string.format("%y", 1)`),
		message(`string.format("%F", 1)`),
		message(`string.format("%")`), message(`string.format("%", 1)`), message(`string.format("%s")`),
		message(`string.format("%c", "x")`), message(`string.format("%q", {})`), message(`string.format("%5q", "x")`),
		message(`string.format("%10.123f", 1)`),
		message(`string.format("%0100d", 1)`), message(`string.format("%100d", 1)`),
		message(`string.format("%.100f", 1)`),
		message(`string.format("%#d", 1)`), message(`string.format("%+s", "x")`),
		message(`string.format("%+x", 1)`),
		message(`string.format("%.3c", 65)`), message(`string.format("%5.2s", "a\0b")`),
		message(`string.format("%f", "x")`), message(`string.format("%f", {})`), message(`string.format("%d %d", 1)`),
		message(`string.format("%-+ #0-+ #0-+ #0-+ #0-+ #0d", 1)`), message(`string.format("%ld", 1)`),
		message(`string.format("%s", setmetatable({}, {__tostring = function() return 1 end}))`),
		message(`string.format("%s", setmetatable({}, {__tostring = function() return {} end}))`),
		message(`("%d"):format({})`), message(`("%d"):format()`), message(`local f = string.format; f("%d")`),
		`return pcall(string.rep)`, `return pcall(string.sub, "x")`, `return pcall(string.format, "%d", {})`,
		`return pcall(string.char, 256)`, `return pcall(string.len)`, `return pcall(string.byte, "x", {})`,
		`return pcall(pcall, string.rep)`, `local ok, message = pcall(("x").rep); return message`,
	}
}
