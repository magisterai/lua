package lua

func init() {
	failure := func(body string) string {
		return "return pcall(function() " + body + " end)"
	}
	conformanceSources["string arithmetic"] = []string{
		`local names = {}
			for name, value in pairs(getmetatable("")) do names[#names + 1] = name .. ":" .. type(value) end
			table.sort(names); return table.concat(names, " ")`,
		`local m = getmetatable(""); return m.__index == string, rawequal(m, getmetatable("x")), m.__concat, m.__band`,
		`return "10" + 1, 1 + "10", "10" * "2", "7" // "2", "7" % "4", "2" ^ "2", "7" / "2", -"2", - "0x10"`,
		`return math.type("10" + 1), math.type("10" * "2"), math.type("1e1" + 1), "0x10" + 0, "1" + "1.0", " 3 " * "4"`,
		failure(`return "abc" + 1`), failure(`return 1 + "abc"`), failure(`return "abc" + "def"`),
		failure(`local s = "abc"; return s * {}`), failure(`return {} - "abc"`), failure(`return -"abc"`),
		failure(`local s = "x"; return -s`), failure(`return "7" % 0`), failure(`return "7" // "0"`),
		failure(`return nil + "1"`), failure(`return "1" + nil`), failure(`return "1" ^ true`),
		failure(`return "10" & 1`), failure(`return "a" | 1`), failure(`return "1.5" ~ 1`), failure(`return ~"1"`),
		`local m = getmetatable("")
			return m.__add("10", 5), m.__add(10, "0x10"), m.__add(1, 2), m.__sub("10", "3.0"), m.__mul(" 3 ", "4"),
				m.__div("7", "2"), m.__idiv("7", "2"), m.__mod("7", "4"), m.__pow("2", "10"), m.__unm("10")`,
		`local m = getmetatable(""); return m.__add("10"), m.__unm("7", "x"), m.__mul("3"), pcall(m.__add)`,
		`local m = getmetatable(""); return pcall(m.__add, "a", 1)`,
		`local m = getmetatable(""); return pcall(m.__add, {}, 2)`,
		`local m = getmetatable(""); return pcall(m.__add, "1", {})`,
		`local m = getmetatable(""); return pcall(m.__unm, "x")`,
		`local m = getmetatable(""); return pcall(m.__unm, {})`,
		`local m = getmetatable(""); return pcall(m.__mod, "7", 0)`,
		`local m = getmetatable(""); return pcall(m.__sub, 1, "x")`,
		`local m = getmetatable(""); return pcall(m.__add, "x")`,
		`local object = setmetatable({}, {__add = function(a, b) return "object: " .. type(a) .. " " .. type(b) end})
			local m = getmetatable("")
			return "10" + object, object + "10", "x" + object, m.__add("x", object), pcall(m.__add, object, "x")`,
		`local object = setmetatable({}, {__add = function() return 1, 2, 3 end, __sub = function() end})
			local m = getmetatable(""); return select("#", m.__add("x", object)), m.__add("x", object), m.__sub("x", object)`,
		`local object = setmetatable({}, {__unm = function() return "negated" end})
			return -object, pcall(getmetatable("").__unm, "x", object)`,
		`local object = setmetatable({}, {__add = function() error("inside", 0) end})
			return pcall(function() return "x" + object end)`,
		`local m = getmetatable(""); m.__add = function(a, b) return "mine" end
			return "1" + 2, 1 + "2", "a" + "b", 1 + 2, pcall(function() return "a" - 1 end)`,
		`getmetatable("").__add = nil; return pcall(function() return "1" + 2 end)`,
		`getmetatable("").__add = nil; return pcall(function() local a, b = 2, "1"; return a + b end)`,
		`getmetatable("").__add = nil; return "3" - 1, "3" * 2`,
		`getmetatable("").__unm = nil; return pcall(function() return -"1" end)`,
		`getmetatable("").__unm = function(a) return "minus " .. a end; return -"1", -1, - "x"`,
		`local m = getmetatable(""); local add = m.__add; m.__add = nil; m.__add = add; return "1" + 2`,
		`local m = getmetatable(""); m.__add = m.__sub; return "5" + 2, 5 + "2"`,
		`local m = getmetatable(""); m.__concat = function() return "joined" end; return "a" .. "b", "a" .. 1, "a" .. {}`,
		`local object = setmetatable({}, {__add = function(a, b) return "object" end})
			getmetatable("").__add = nil; return "1" + object, object + "1"`,
		`local m = getmetatable(""); local total = 0
			for index = 1, 100 do total = total + "2" * index end
			collectgarbage(); return total, m.__add(total, "1")`,
		`local m = getmetatable(""); for name in pairs(m) do if name ~= "__index" then m[name] = nil end end
			collectgarbage(); collectgarbage()
			local t = {}; for index = 1, 50 do t[index] = function() return index end end
			return pcall(function() return "1" + 1 end)`,
		`local a, b = "10", 3; return a + b, a - b, a * b, a / b, a // b, a % b, a ^ b, b + a, b - a, b * a`,
		`return "10" + 1 == 11, "10" == 10, "0x10" + 0 == 16, ("5"):rep("2" + 1)`,
		`return pcall(string.rep, "x", "2" + "x")`,
	}
}
