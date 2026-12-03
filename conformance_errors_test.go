package lua

// every chunk returns the message of one failure. the operands are temporaries: C Lua names a
// variable in the message when it knows one, which this implementation does not yet do.
func init() {
	message := func(body string) string {
		return "local ok, message = pcall(function() " + body + " end); return message"
	}
	bodies := []string{
		`return "abc" + 1`, `return 1 + "abc"`, `return {} + 1`, `return 1 + {}`, `return nil + {}`,
		`return "abc" + {}`, `return {} + "abc"`, `return "a" + "b"`, `return "a" - 1`, `return "a" * 1`,
		`return "a" / 1`, `return "a" // 1`, `return "a" % 1`, `return "a" ^ 1`, `return 1 - {}`, `return true * 2`,
		`return -{}`, `return -"x"`, `return -nil`, `return #5`, `return #nil`, `return ~{}`, `return ~1.5`,
		`return 1 & {}`, `return {} & 1`, `return 1.5 & {}`, `return 1.5 & 2`, `return 1 | 2^70`, `return {} << 1`,
		`return 1 < {}`, `return {} < {}`, `return "a" < 1`, `return nil <= nil`, `return 1 > "x"`, `return {} >= 2`,
		`return true < false`, `return (function() end) < 1`,
		`return (nil).x`, `return (5)[1]`, `return (true).x`, `(nil).x = 1`, `(5).x = 1`,
		`return 1 .. {}`, `return {} .. 1`, `return nil .. nil`, `return "a" .. true`, `return ({} .. {})`,
		`return (nil)()`, `return (5)()`, `return ({})()`, `return (true)(1, 2)`,
		`return 1 // 0`, `return 1 % 0`, `return (-5) // 0`,
		`for i = "a", 2 do end`, `for i = 1, "x" do end`, `for i = 1, 2, {} do end`, `for i = 1, 2, 0 do end`,
		`for i = 1.0, 2, 0 do end`, `for i = {}, {}, {} do end`, `for i = 1, 2.5, "s" do end`, `for i = nil, 1 do end`,
		`local t = {}; t[nil] = 1`, `local t = {}; t[0/0] = 1`, `return next({}, "nokey")`, `rawset({}, nil, 1)`,
		`return setmetatable({}, {__name = "MyType"}) + 1`, `return setmetatable({}, {__name = "MyType"}) < 1`,
		`return 1 < setmetatable({}, {__name = "MyType"})`, `setmetatable({}, {__name = "MyType"})()`,
		`return #setmetatable({}, {__name = 5}) .. {}`,
		`return setmetatable({}, {__name = "A"}) < setmetatable({}, {__name = "A"})`,
		`return setmetatable({}, {__index = function() error("in index", 0) end}).x`,
		`return setmetatable({}, {__index = 5}).x`, `setmetatable({}, {__newindex = 5}).x = 1`,
		`setmetatable({}, {__newindex = true}).x = 1`, `return setmetatable({}, {__call = 5})()`,
		`error("plain", 0)`, `error()`, `error(nil)`, `error(42)`, `error(true)`, `error("level two", 2)`,
		`assert(false)`, `assert(nil, "custom")`, `assert(false, 7)`, `assert(1 == 2, nil)`,
		`pairs()`, `pairs(5)`, `pairs(nil)`, `ipairs()`, `setmetatable(1, {})`, `setmetatable({}, 1)`, `setmetatable()`,
		`type()`, `tostring()`, `tonumber()`, `tonumber(1, 10)`, `tonumber("1", 99)`, `select(0)`, `select({})`,
		`select(-9, 1)`, `xpcall()`, `xpcall(print)`, `xpcall(print, 5)`, `collectgarbage("nonsense")`, `rawlen(5)`,
		`load()`, `load(true)`, `getmetatable()`, `rawequal(1)`, `rawget({})`, `rawget(5, 1)`, `rawset(5, 1, 2)`,
		`next()`, `next(5)`, `setmetatable(setmetatable({}, {__metatable = 1}), {})`,
	}
	sources := make([]string, 0, len(bodies)+8)
	for _, body := range bodies {
		sources = append(sources, message(body))
	}
	// where the position is reported: the failing function, or the caller of a host function.
	sources = append(sources,
		`local ok, message = pcall(error, "direct"); return message`,
		`local ok, message = pcall(error, "direct", 1); return message`,
		`local ok, message = pcall(error, "direct", 2); return message`,
		`local function raise() error("inner") end
			local ok, message = pcall(raise); return message`,
		`local function raise() error("blame the caller", 2) end
			local function caller() raise() end
			local ok, message = pcall(caller); return message`,
		`local function raise() error("far", 3) end
			local function caller() raise() end
			local function outer() caller() end
			local ok, message = pcall(outer); return message`,
		`local ok, message = pcall(function()
				local value = {}
				return {} + 1
			end)
			return message`,
		`local ok, message = pcall(function()
				return tonumber()
			end)
			return message`,
		`local ok, message = pcall(pcall, tonumber); return ok, message`,
		`local ok, inner, message = pcall(pcall, tonumber); return inner, message`,
		`local function fail() return (nil)() end
			local ok, message = pcall(fail); return message`,
		`local ok, message = xpcall(function() return {} .. "" end, function(m) return "handled: " .. m end)
			return message`,
	)
	conformanceSources["errors"] = sources
}
