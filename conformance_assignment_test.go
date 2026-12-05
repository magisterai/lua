package lua

// the reference reads what an assignment stores into when it makes the store, after the values
// are computed: a value that assigns to the variable holding the table decides where the store
// goes. only a variable that a later target of the same assignment assigns is read before.
func init() {
	conformanceSources["what an assignment stores into"] = []string{
		`local t = {}
			local function f() t = {name = "new"} return 5 end
			local old = t
			t[1] = f()
			return t[1], old[1], t.name`,
		`local u = {}
			local function g() u = {name = "new"} return "k" end
			local old = u
			u[g()] = 1
			return u.k, old.k`,
		`local v = {}
			local old = v
			v.x, v = 1, {name = "new"}
			return v.x, old.x`,
		`local i, a = 1, {}
			i, a[i] = i + 1, 20
			return i, a[1], a[2]`,
		`local i, a = 1, {}
			a[i], i = 30, 2
			return i, a[1], a[2]`,
		`local b, i = {{}, {}}, 1
			b[i].x, b[i + 1].y, i = "first", "second", 2
			return b[1].x, b[2].y, i`,
		`local up = {}
			local keep = up
			local function swap() up = {tag = "swapped"} return 1 end
			local function run() up.field = swap() return up.field, keep.field end
			return run()`,
		`local up = {}
			local keep = up
			local function swap() up = {tag = "swapped"} return 1 end
			local function run() up[1] = swap() return up[1], keep[1] end
			return run()`,
		`local first, second = {}, {}
			local _ENV = first
			local function change() _ENV = second return "set" end
			gx = change()
			return first.gx, second.gx`,
		`local first, second = {}, {}
			local function outer()
				local _ENV = first
				local function inner()
					local function change() _ENV = second return "set" end
					gy = change()
					return first.gy, second.gy
				end
				return inner()
			end
			return outer()`,
		`local old = _ENV
			local _ENV = setmetatable({}, {__index = old})
			local first = _ENV
			gz, _ENV = 7, setmetatable({}, {__index = old})
			return rawget(first, "gz"), rawget(_ENV, "gz")`,
		`local old = _ENV
			x, _ENV = 7, {}
			return old.x, x`,
		`local a, b = {}, nil
			local keep = a
			local function foo() b, a.x, a = a, 10, 20 end
			foo()
			return a, b == keep, keep.x`,
		`local a, keep = nil, {}
			local kept = keep
			local function bar() a, keep.y, keep = keep, 1, 2 end
			bar()
			return a == kept, kept.y, keep`,
		`local a, i, j, b
			a = {'a', 'b'}; i = 1; j = 2; b = a
			i, a[i], a, j, a[j], a[i + j] = j, i, i, b, j, i
			return i, b[1], a, j == b, b[2], b[3]`,
		`local q = {}
			q.a, q.b, q.c = (function() return 1, 2, 3 end)()
			return q.a, q.b, q.c`,
		`local r, s = {}, {}
			r.x, s.x, r, s = 1, 2, s, r
			return r.x, s.x`,
		`local z = {n = 0}
			z.n, z.m = z.n + 1, z.n + 2
			return z.n, z.m`,
		`local t = setmetatable({}, {__newindex = function(self, key, value) rawset(self, key, value * 2) end})
			local function f() t = setmetatable({}, getmetatable(t)) return 4 end
			local old = t
			t.k = f()
			return t.k, old.k`,
		`local t = {}
			local k = "a"
			local function f() k = "b" return 1 end
			t[k] = f()
			return t.a, t.b`,
	}
}
