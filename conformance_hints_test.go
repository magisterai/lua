package lua

// one instruction reads or writes a constant key in many different tables. the slot it remembers
// from one table is only a guess for the next, and every case here makes that guess wrong in a
// different way.
func init() {
	conformanceSources["hints"] = []string{
		`local function get(t) return t.x end
			local a, b, c = {x = 1}, {y = 0, x = 2}, {p = 0, q = 0, r = 0, s = 0, x = 3}
			return get(a), get(b), get(c), get(a), get({}), get({y = 9}), get(c), get(b)`,
		`local function get(t) return t.x end
			local t = {x = 1}; local first = get(t); t.x = nil; local gone = get(t); t.x = 5
			return first, gone, get(t)`,
		`local function get(t) return t.x end
			local base = {x = "inherited"}; local t = setmetatable({x = "own"}, {__index = base})
			local own = get(t); t.x = nil; local inherited = get(t); t.x = "again"
			return own, inherited, get(t), get(base)`,
		`local function get(t) return t.x end
			local calls = 0
			local t = setmetatable({x = 1}, {__index = function() calls = calls + 1; return "computed" end})
			local own = get(t); t.x = nil; return own, get(t), get(t), calls`,
		`local function get(t) return t.x end
			local t = {x = 1}; local before = get(t)
			for index = 1, 100 do t["key" .. index] = index end
			local grown = get(t)
			for index = 1, 100 do t["key" .. index] = nil end
			return before, grown, get(t)`,
		`local function get(t) return t.x, t.y end
			local a, b = {x = 1, y = 2}, {y = 3, x = 4}; local total = 0
			for round = 1, 20 do local p, q = get(round % 2 == 0 and a or b); total = total + p * 10 + q end
			return total`,
		`local function get(t) return t.x end
			return get({10, 20, x = 1}), get({x = 2, 10, 20}), pcall(get, 5), pcall(get, nil), (pcall(get, "str"))`,
		`local function set(t, v) t.x = v end
			local a, b = {x = 1}, {y = 0, x = 2}
			set(a, 10); set(b, 20); set(a, 11); set({}, 1); set(b, 21)
			return a.x, b.x, b.y`,
		`local function set(t, v) t.x = v end
			local t = {x = 1}; set(t, nil); local gone = t.x; local empty = next(t) == nil
			set(t, 2); set(t, nil); set(t, 3)
			local count = 0; for _ in pairs(t) do count = count + 1 end
			return gone, empty, t.x, count`,
		`local function set(t, v) t.x = v end
			local log = ""
			local function record(self, key, value) log = log .. key .. value; rawset(self, key, value) end
			local t = setmetatable({}, {__newindex = record})
			set(t, 1); set(t, 2); t.x = nil; set(t, 3); set(t, 4)
			return log, t.x`,
		`local function set(t, v) t.x = v end
			local sink = {}
			local t = setmetatable({}, {__newindex = sink})
			set(t, 1); local own = rawget(t, "x"); rawset(t, "x", 0); set(t, 2)
			return own, sink.x, t.x`,
		`local function bump(t) t.count = t.count + 1 end
			local a, b = {count = 0}, {other = true, count = 100}
			for round = 1, 50 do bump(a); bump(b) end
			return a.count, b.count`,
		`local function set(t, v) t.x = v end
			local t = {x = 1}
			for index = 1, 100 do t["key" .. index] = index end
			set(t, 2); local grown = t.x
			for index = 1, 100 do t["key" .. index] = nil end
			set(t, 3); return grown, t.x, pcall(set, 5, 1), (pcall(set, nil, 1))`,
		`local weak = setmetatable({}, {__mode = "v"})
			local function get() return weak.x end
			local function set(v) weak.x = v end
			set({}); collectgarbage(); local cleared = get(); set("text"); collectgarbage()
			return cleared, get()`,
		`local function method(object) return object:name() end
			local A = {}; A.__index = A; function A:name() return "a" end
			local B = setmetatable({}, {__index = A}); B.__index = B
			local a, b = setmetatable({}, A), setmetatable({}, B)
			local first = method(a) .. method(b); function B:name() return "b" end
			local second = method(a) .. method(b); b.name = function() return "own" end
			return first, second, method(a) .. method(b)`,
		`x = 1; local function read() return x end; local first = read(); x = nil; local gone = read(); x = 7
			return first, gone, read()`,
		`local function make() return {a = 1, b = 2, c = 3} end
			local total = 0
			for round = 1, 30 do local t = make(); t.a = t.a + round; t.c = nil; total = total + t.a + t.b + (t.c or 0) end
			return total`,
	}
}
