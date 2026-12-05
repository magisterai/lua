package lua

func init() {
	const setup = `local log = ""
			local function object(name)
				return setmetatable({name = name}, {__concat = function(a, b)
					local left = type(a) == "table" and a.name or tostring(a)
					local right = type(b) == "table" and b.name or tostring(b)
					log = log .. left .. "+" .. right .. " "
					return object("(" .. left .. right .. ")")
				end})
			end
			local A, B, C = object("A"), object("B"), object("C")
			local function message(f) return (select(2, pcall(f))) end
			local t, n, u = {}, nil, "u"
			`
	chunks := []string{
		// a chain is joined from the right: the strings and numbers at its end at once, and a
		// handler for the two values where one is neither.
		`return ("x" .. A .. "y" .. "z" .. B .. 1 .. 2 .. C .. "end").name, log`,
		`return (1 .. 2 .. A .. 3 .. 4.5 .. "s").name, log`,
		`return (A .. B .. C).name, ((A .. B) .. C).name, (A .. (B .. C)).name, ("a" .. ("b" .. A)).name, log`,
		`return 1 .. 2, 1 .. 2 .. 3, "a" .. 1.5 .. -2 .. 1e100 .. 2^53 .. "", "" .. "" .. "", "" .. 1 .. "",
			math.maxinteger .. math.mininteger .. 0.1 .. -0.0 .. 1 / 0 .. "|"`,
		`local long = ("ab"):rep(1000) .. ("cd"):rep(1000) .. ("ef"):rep(1000) .. 1 .. ("gh"):rep(1000)
			return #long, long:sub(1999, 2002), long:sub(5999, 6003)`,
		`local parts = ""
			for index = 1, 20 do parts = parts .. "i" .. index .. "," .. index * 2 .. ";" end
			local a, b, c, d = "a", "b", "c", "d"
			return parts, a .. b .. c .. d .. a .. b .. c .. d, (a .. b) .. (c .. d), a .. (b .. c) .. d`,
		`return message(function() return "a" .. "b" .. n end), message(function() return n .. "b" .. "c" end),
			message(function() return "a" .. t .. "c" end), message(function() return u .. t.x .. u end),
			message(function() return u .. u .. {} end), message(function() return u .. u .. print end),
			message(function() return 1 .. true .. 2 end), message(function() return t .. t .. t end),
			message(function() return A .. n .. "z" end), message(function() return (n .. A .. "z").name end)`,
		`return message(function() local a, b, c = "a", nil, "c" return a ..
				b ..
				c end),
			message(function() return setmetatable({}, {__concat = function() error("in handler") end}) .. "a" .. "b" end),
			message(function() return "a" .. setmetatable({}, {__concat = 5}) .. "b" end),
			message(function() return "a" .. setmetatable({}, {__concat = function() return nil end}) .. "b" end)`,
		// a handler is a frame of the coroutine, so it may yield, more than once in one chain.
		`local Y = setmetatable({}, {__concat = function(a, b)
				return "<" .. coroutine.yield(type(a) .. type(b)) .. ">"
			end})
			local co = coroutine.wrap(function() return "a" .. Y .. "b" .. "c" .. Y .. "d" end)
			return co(), co("first"), co("second")`,
		`local Y = setmetatable({}, {__concat = function(a, b) coroutine.yield() error("after the yield") end})
			local co = coroutine.create(function() return "a" .. "b" .. Y .. "c" end)
			coroutine.resume(co)
			local status = coroutine.status(co)
			return status, coroutine.resume(co)`,
		`local seen = ""
			local V = setmetatable({}, {__concat = function(a, b) seen = seen .. type(a) .. type(b) .. ";" return "v" end})
			local first, second = "p", "q"
			local handled = first .. V .. second .. V .. first
			return handled, seen, debug.traceback and select(2, pcall(function()
				return "a" .. setmetatable({}, {__concat = function() return debug.traceback("at", 1) end}) .. "b"
			end)) ~= nil`,
		// the operands are copied where the reference copies them, which the lines of a hook show.
		`local function lines(f)
				local seen = ""
				debug.sethook(function(_, line) seen = seen .. line .. " " end, "l")
				f()
				debug.sethook()
				return seen
			end
			return lines(function()
				local a, b, c = "a", "b", "c"
				local s = a ..
					b ..
					c
				local r = a .. b
				local q = a ..
					b
				local p = a
					.. b
					.. c .. a
				return s
			end), lines(function()
				local s = "x" ..
					tostring(1) ..
					(2 ..
					 3)
				local w = ("a" .. "b") ..
					"c"
				return w
			end)`,
		// the instruction runs again after a handler: a hook is told of each line once all the same.
		`local H = setmetatable({}, {__concat = function(a, b)
				return "h"
			end})
			local function events(f, mask)
				local seen = ""
				debug.sethook(function(event, line) seen = seen .. (line or event:sub(1, 1)) .. " " end, mask)
				f()
				debug.sethook()
				return seen
			end
			return events(function()
				local s = "a" ..
					H ..
					"b" ..
					H ..
					"c"
				return s
			end, "l"), events(function()
				local s = "a" .. H .. "b" .. H .. "c"
				return s
			end, "l"), events(function()
				local s = "a" .. H .. "b" .. H .. "c"
				return s
			end, "cr")`,
		`local co = coroutine.wrap(function()
				local Y = setmetatable({}, {__concat = function(a, b) coroutine.yield("y") return "r" end})
				local s = "a" ..
					Y ..
					"b" ..
					Y
				return s
			end)
			local seen = ""
			debug.sethook(function(_, line) seen = seen .. line .. " " end, "l")
			local first = co()
			local second = co()
			local third = co()
			debug.sethook()
			return first, second, third, seen`,
	}
	for index := range chunks {
		chunks[index] = setup + chunks[index]
	}
	conformanceSources["concatenation chains"] = chunks
}
