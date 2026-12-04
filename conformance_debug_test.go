package lua

func init() {
	conformanceSources["debug information"] = []string{
		`local i = debug.getinfo(1)
			return i.currentline, i.what, i.short_src, i.linedefined, i.lastlinedefined, i.nups, i.nparams,
				i.isvararg, i.istailcall, i.extraargs, i.namewhat, i.name, i.ftransfer, i.ntransfer, i.func ~= nil`,
		`local function f(a, b, ...)
				local i = debug.getinfo(1, "nSlutf")
				return i.currentline, i.what, i.short_src, i.linedefined, i.lastlinedefined, i.nups, i.nparams,
					i.isvararg, i.istailcall, i.namewhat, i.name, i.func == f, i.activelines
			end
			return f()`,
		`local i = debug.getinfo(print)
			return i.currentline, i.what, i.short_src, i.source, i.linedefined, i.lastlinedefined, i.nups,
				i.nparams, i.isvararg, i.istailcall, i.namewhat, i.name, i.func == print`,
		`local function lines(f)
				local found = {}
				for line in pairs(debug.getinfo(f, "L").activelines) do found[#found + 1] = line end
				table.sort(found)
				return table.concat(found, " ")
			end
			local function f(a)
				local x = a

				if x then
					x = x + 1
				end
				local made = function()
					return x
				end
				return made
			end
			local function g(...) return ... end
			return lines(f), lines(f(1)), lines(g), lines(1), debug.getinfo(print, "L").activelines`,
		`local function count(t) local n = 0 for _ in pairs(t) do n = n + 1 end return n end
			return count(debug.getinfo(1, "")), count(debug.getinfo(1, "l")), count(debug.getinfo(1, "S")),
				count(debug.getinfo(1, "u")), count(debug.getinfo(1, "t")), count(debug.getinfo(1, "r")),
				count(debug.getinfo(1, "n")), count(debug.getinfo(1, "f")), count(debug.getinfo(print, "nSl"))`,
		`return debug.getinfo(1000), debug.getinfo(-1), select("#", debug.getinfo(1000)), pcall(debug.getinfo, 1, "X")`,
		`return pcall(debug.getinfo, 1, ">S")`,
		`return pcall(debug.getinfo, {})`,
		`return pcall(debug.getinfo)`,
		`return pcall(debug.getinfo, 1, {})`,
		// how a function was called names it.
		`local function who() local i = debug.getinfo(2, "n") return i.namewhat .. ":" .. tostring(i.name) end
			function globalFunction() return (who()) end
			local function localFunction() return (who()) end
			local t = {field = function() return (who()) end}
			function t:method() return (who()) end
			local function viaUpvalue() return (localFunction()) end
			local anonymous = (function() return (who()) end)()
			return globalFunction(), localFunction(), t.field(), t:method(), viaUpvalue(), anonymous,
				t["field"](), (pcall(localFunction)), select(2, pcall(localFunction))`,
		`local function who() local i = debug.getinfo(2, "n") return i.namewhat .. ":" .. tostring(i.name) end
			local names = {}
			local t = setmetatable({}, {
				__index = function() return who() end, __newindex = function() names[#names + 1] = who() end,
				__call = function() return who() end, __add = function() return who() end,
				__concat = function() return who() end, __len = function() return who() end,
				__unm = function() return who() end, __eq = function() names[#names + 1] = who() return true end,
				__lt = function() names[#names + 1] = who() return true end,
				__le = function() names[#names + 1] = who() return true end,
				__close = function() names[#names + 1] = who() end, __band = function() return who() end,
			})
			t.x = 1
			local _ = t == setmetatable({}, getmetatable(t)), t < t, t <= t
			do local c <close> = t end
			for _ in function() names[#names + 1] = who() end do end
			return t.x, t(), t + 1, 1 + t, t .. "s", #t, -t, t & 1, table.concat(names, " ")`,
		// a tail call leaves nothing that says how the function was called.
		`local function inner() local i = debug.getinfo(1, "nt") return i.istailcall, i.name, i.namewhat end
			local function outer() return inner() end
			local function plain() local a, b, c = inner() return a, b, c end
			local a, b, c = outer()
			return a, b, c, plain()`,
		`local u = function(...) return debug.getinfo(1, "t").extraargs, select("#", ...) end
			local results = {u(1, 2)}
			for i = 1, 15 do
				u = setmetatable({}, {__call = u})
				results[#results + 1] = u(1, 2)
			end
			u = setmetatable({}, {__call = u})
			return table.concat(results, " "), pcall(u, 1)`,
		`local a = {}
			for i = 1, 16 do a = setmetatable({}, {__call = a}) end
			setmetatable(a, {__call = a})
			return pcall(a), pcall(function() return a() end)`,
		// another thread.
		`local co = coroutine.create(function(x)
				local inside = x
				coroutine.yield()
			end)
			local before = debug.getinfo(co, 0)
			coroutine.resume(co, 5)
			local top, body = debug.getinfo(co, 0, "S"), debug.getinfo(co, 1, "Sl")
			return before, top.what, body.what, body.currentline, debug.getinfo(co, 2), debug.getlocal(co, 1, 1)`,
		`local co = coroutine.create(function(x) local inside = x; coroutine.yield() end)
			coroutine.resume(co, 5)
			local name, value = debug.getlocal(co, 1, 2)
			return name, value, debug.setlocal(co, 1, 2, 9), select(2, debug.getlocal(co, 1, 2)),
				pcall(debug.getlocal, co, 5, 1)`,
		`return type(debug.getregistry()), debug.getregistry() == debug.getregistry(), debug.getuservalue(1, 1),
			debug.getuservalue({}), pcall(debug.setuservalue, 1, 1)`,
	}
	conformanceSources["debug variables"] = []string{
		`local function names(level)
				local found = {}
				for index = 1, 50 do
					local name = debug.getlocal(level + 1, index)
					if not name or name == "(temporary)" then break end
					found[#found + 1] = name
				end
				return table.concat(found, " ")
			end
			local function f(a, b, ...)
				local first = 1
				local inBlock, inLoop
				do local hidden = 2; inBlock = names(1) end
				for i = 1, 1 do local inner = i; inLoop = names(1) end
				local last = 3
				return names(1), inBlock, inLoop
			end
			local function g(only) return names(1) end
			local function h(...t) return names(1) end
			return names(1), g(), h(), f()`,
		`local function f(a, b, ...)
				local x = "local"
				return debug.getlocal(1, 1), select(2, debug.getlocal(1, 2)), select(2, debug.getlocal(1, 4)),
					debug.getlocal(1, 0), debug.getlocal(1, 200)
			end
			return f("A", "B", "extra")`,
		`local function f(a, b, ...)
				local name1, value1 = debug.getlocal(1, -1)
				local name2, value2 = debug.getlocal(1, -2)
				return name1, value1, name2, value2, debug.getlocal(1, -3)
			end
			local function g(a) return debug.getlocal(1, -1) end
			local function h(...t) return debug.getlocal(1, -1), t.n end
			return f(1, 2, "x", "y"), g(1, 2), h(7, 8)`,
		`local function f(a, b, ...) end
			return debug.getlocal(f, 1), debug.getlocal(f, 2), debug.getlocal(f, 3), debug.getlocal(f, 0),
				debug.getlocal(print, 1), select("#", debug.getlocal(f, 1))`,
		`local function f(a)
				local b = 2
				local set = debug.setlocal(1, 1, "A")
				local missing = debug.setlocal(1, 100, 0)
				debug.setlocal(1, 2, 20)
				return a, b, set, missing
			end
			return f(1)`,
		`return pcall(debug.getlocal, 100, 1)`,
		`return pcall(debug.setlocal, 100, 1, 2)`,
		`return pcall(debug.getlocal, 1)`,
		`return pcall(debug.setlocal, 1, 1)`,
		`return pcall(debug.getlocal, {}, 1)`,
		// upvalues.
		`local a, b = 1, 2
			local function f() return a + b end
			local name1, value1 = debug.getupvalue(f, 1)
			local name2, value2 = debug.getupvalue(f, 2)
			return name1, value1, name2, value2, select("#", debug.getupvalue(f, 3)), select("#", debug.getupvalue(f, 0)),
				select("#", debug.getupvalue(print, 1)), debug.setupvalue(f, 1, 10), f(), a,
				select("#", debug.setupvalue(f, 3, 0))`,
		`local function chunk() return x end
			return debug.getupvalue(chunk, 1), (debug.getupvalue(load("return y"), 1))`,
		`return pcall(debug.getupvalue, 1, 1)`,
		`return pcall(debug.getupvalue, print)`,
		`return pcall(debug.setupvalue, print, 1)`,
		`local a, b
			local function f() return a, b end
			local function g() return b, a end
			local function h() local c; return function() return c, a end end
			return debug.upvalueid(f, 1) == debug.upvalueid(g, 2), debug.upvalueid(f, 2) == debug.upvalueid(g, 1),
				debug.upvalueid(f, 1) == debug.upvalueid(f, 2), debug.upvalueid(f, 1) == debug.upvalueid(f, 1),
				debug.upvalueid(h(), 1) == debug.upvalueid(h(), 1), debug.upvalueid(h(), 2) == debug.upvalueid(f, 1),
				debug.upvalueid(f, 3), debug.upvalueid(f, 0), pcall(debug.upvalueid, 1, 1)`,
		`local function make(a, b) return function() return a + b end end
			local foo1, foo2, foo3 = make(3, 5), make(5, 3), make(10, 5)
			debug.upvaluejoin(foo1, 2, foo2, 2)
			local first = foo1() .. " " .. foo2()
			debug.upvaluejoin(foo3, 2, foo2, 1)
			local second = foo3()
			debug.upvaluejoin(foo3, 2, foo2, 2)
			return first, second, foo3(), debug.upvalueid(foo3, 2) == debug.upvalueid(foo2, 2),
				pcall(debug.upvaluejoin, foo1, 3, foo2, 1)`,
		`local function f() return x end
			return pcall(debug.upvaluejoin, f, 1, f, 3)`,
		`local function f() return x end
			return pcall(debug.upvaluejoin, print, 1, f, 1)`,
		`local function f() return x end
			return pcall(debug.upvaluejoin, f, 1, print, 1)`,
		`local function f() return x end
			return pcall(debug.upvaluejoin, f, 0, f, 1)`,
		// a joined upvalue is shared from then on.
		`local counter = 0
			local function increment() counter = counter + 1 return counter end
			local other = 100
			local function read() return other end
			debug.upvaluejoin(read, 1, increment, 1)
			increment(); increment()
			collectgarbage()
			return read(), counter`,
	}
	conformanceSources["metatables of every type"] = []string{
		`local function try(f, ...)
				local r = table.pack(pcall(f, ...))
				for i = 1, r.n do r[i] = tostring(r[i]) end
				return table.concat(r, " ")
			end
			local mt = {__index = function(v, k) return "idx:" .. tostring(k) end,
				__call = function(v, a) return "call:" .. tostring(a) end,
				__add = function(a, b) return "add" end, __concat = function(a, b) return "cat" end,
				__len = function(v) return 99 end, __unm = function(v) return "unm" end,
				__lt = function(a, b) return true end, __le = function(a, b) return false end,
				__eq = function(a, b) return true end, __name = "MyType",
				__newindex = function(v, k, x) rawset(_G, "stored", tostring(k) .. "=" .. tostring(x)) end,
				__close = function() rawset(_G, "closed", true) end, __bnot = function() return "bnot" end,
				__idiv = function() return "idiv" end, __band = function() return "band" end,
				__shl = function() return "shl" end}
			local b = true
			local before = getmetatable(true)
			local returned = debug.setmetatable(true, mt)
			local used = try(function()
				return b.x, b(5), b + 1, 1 + b, b .. "s", #b, -b, b < false, b <= false, b == false, ~b, b // 2,
					b & 1, b << 1
			end)
			local written = try(function() b.field = 3; return stored end)
			local chained = try(function() return b.x.y end)
			local closing = try(function() do local c <close> = true end return closed end)
			local argument = try(string.rep, b)
			local compared = try(function() return b > 1, b >= 1 end)
			local same = getmetatable(true) == mt and getmetatable(false) == mt and debug.getmetatable(b) == mt
			debug.setmetatable(true, nil)
			return before, returned, used, written, chained, closing, argument, compared, same,
				try(function() return b.x end), try(function() return b() end), try(function() return #b end),
				getmetatable(true)`,
		`local mt = {__index = function(v, k) return "idx:" .. tostring(k) end,
				__call = function(v, a) return "call:" .. tostring(a) end, __add = function() return "add" end,
				__len = function() return 99 end, __name = "Nothing"}
			local n = nil
			debug.setmetatable(nil, mt)
			local ok1, a, b, c, d, e = pcall(function() return n.x, n(5), n + 1, #n, undefinedGlobal.y end)
			local ok2, f = pcall(function() local t = {} return t.a.b end)
			local ok3, g = pcall(math.floor, n)
			debug.setmetatable(nil, nil)
			return ok1, a, b, c, d, e, ok2, f, ok3, g, pcall(function() return n.x end)`,
		`local mt = {__index = function(v, k) return "idx:" .. tostring(k) end, __len = function() return 99 end,
				__add = function() return "add" end, __lt = function() return true end,
				__concat = function() return "cat" end}
			local p = print
			debug.setmetatable(print, mt)
			local results = table.pack(pcall(function()
				return p.x, #p, p + 1, (function() end).y, p < p, p .. "", getmetatable(pcall) == mt
			end))
			debug.setmetatable(print, nil)
			return table.unpack(results, 1, results.n)`,
		`local mt = {__index = function(v, k) return "idx:" .. tostring(k) end,
				__call = function(v, a) return "call:" .. tostring(a) end, __len = function() return 99 end,
				__band = function() return "band" end, __name = "Num"}
			local one, half = 1, 1.5
			debug.setmetatable(1, mt)
			local results = table.pack(pcall(function()
				return one.x, half.y, one(2), #one, one & half, half & one, math.type(one + 2), one .. 2,
					getmetatable(2.5) == mt, getmetatable(7) == mt
			end))
			local shift = table.pack(pcall(function() return one << half end))
			local argument = table.pack(pcall(setmetatable, 1, {}))
			local wanted = table.pack(pcall(string.rep, "x", {}))
			debug.setmetatable(1.5, nil)
			return results.n, shift[1], shift[2], argument[2], wanted[2], getmetatable(1),
				table.unpack(results, 1, results.n)`,
		`local co = coroutine.create(function() end)
			debug.setmetatable(co, {__index = function(v, k) return "idx:" .. k end, __len = function() return 7 end,
				__call = function(v, a) return "call:" .. tostring(a) end})
			local results = table.pack(pcall(function() return co.x, #co, co(1), coroutine.status(co) end))
			debug.setmetatable(co, nil)
			return table.unpack(results, 1, results.n)`,
		`local original = getmetatable("")
			debug.setmetatable("", {__index = function(s, k) return "S" .. k end, __name = "Str"})
			local a = ("x").foo
			local ok1, b = pcall(function() return ("x"):len() end)
			local ok2, c = pcall(function() return "10" + 1 end)
			local ok3, d = pcall(math.floor, "x")
			debug.setmetatable("", original)
			return a, ok1, b, ok2, c, ok3, d, #"abc", ("x"):rep(2)`,
		`return pcall(debug.setmetatable, 1, 2)`,
		`return pcall(debug.setmetatable, 1)`,
		`return pcall(debug.getmetatable)`,
		`local t = {}
			local protected = setmetatable({}, {__metatable = "locked"})
			return debug.setmetatable(t, {__index = {x = 1}}) == t, t.x, debug.getmetatable(protected).__metatable,
				debug.setmetatable(protected, nil) == protected, getmetatable(protected), debug.setmetatable(5, nil)`,
	}
	conformanceSources["message handlers and the stack"] = []string{
		// the handler runs where the error was raised: it sees the functions that failed.
		`local function depth() local n = 0 while debug.getinfo(n + 2, "f") do n = n + 1 end return n end
			local outside = depth()
			local function deep(n) if n == 0 then error("bottom") end return (deep(n - 1)) end
			local ok, inside = xpcall(function() deep(5) end, function() return depth() end)
			return ok, inside - outside`,
		`return xpcall(function() local secret = 42; error("x") end,
			function(m) local name, value = debug.getlocal(3, 1); return name .. "=" .. tostring(value) end)`,
		`local function head(text) return (text:match("^(.-in main chunk)")) end
			return head(select(2, xpcall(function() local t = nil; return t.x end, debug.traceback)))`,
		`local function head(text) return (text:match("^(.-in main chunk)")) end
			local function tb(m) return debug.traceback(m, 1) end
			return head(select(2, xpcall(function() table.sort({3, 2, 1}, function(a, b) error("cmp") end) end, tb)))`,
		`local function head(text) return (text:match("^(.-in main chunk)")) end
			local function tb(m) return debug.traceback(m, 1) end
			return head(select(2, xpcall(function()
				return ("abc"):gsub("b", function() local x = nil; return x.y end)
			end, tb)))`,
		`local function head(text) return (text:match("^(.-in main chunk)")) end
			local function tb(m) return debug.traceback(m, 1) end
			return head(select(2, xpcall(function()
				local t = setmetatable({}, {__index = function(t, k) error("idx") end}); return t.x
			end, tb))), head(select(2, xpcall(function() for x in function() error("iter") end do end end, tb)))`,
		`local function head(text) return (text:match("^(.-in main chunk)")) end
			local function tb(m) return debug.traceback(m, 1) end
			local function t3() error("tail") end
			local function t2() return t3() end
			local function t1() return t2() end
			return head(select(2, xpcall(t1, tb)))`,
		`local function head(text) return (text:match("^(.-in main chunk)")) end
			return head(debug.traceback("message")), head(debug.traceback("message", 0)), head(debug.traceback()),
				head(debug.traceback(nil, 1)), debug.traceback(12, 1000), debug.traceback("only", 1000),
				debug.traceback(true), debug.traceback(print) == print, pcall(debug.traceback, "x", {})`,
		`local co = coroutine.create(function() local function inner() error("dead") end inner() end)
			coroutine.resume(co)
			local suspended = coroutine.create(function() coroutine.yield() end)
			coroutine.resume(suspended)
			return debug.traceback(co), coroutine.status(co), debug.traceback(suspended), debug.traceback(suspended, "m", 1),
				debug.traceback(coroutine.create(print)), debug.traceback(suspended, nil, 5)`,
		`return xpcall(function() local function r() return 1 + r() end return r() end, function(m)
			return (m:gsub("^.-:%d+: ", "")) .. ":" .. tostring(debug.getinfo(150, "f") ~= nil)
		end)`,
	}
	conformanceSources["light userdata"] = []string{
		`local function try(f, ...)
				local r = table.pack(pcall(f, ...))
				for i = 1, r.n do r[i] = tostring(r[i]) end
				return table.concat(r, " ")
			end
			local a, b
			local function f() return a, b end
			local u, v = debug.upvalueid(f, 1), debug.upvalueid(f, 2)
			return type(u), math.type(u), u == u, u == v, u == debug.upvalueid(f, 1), rawequal(u, debug.upvalueid(f, 1)),
				tostring(u):match("^userdata: 0x%x+$") ~= nil, string.format("%p", u) == string.format("%p", u),
				string.format("%s", u) == tostring(u)`,
		`local function try(f, ...)
				local r = table.pack(pcall(f, ...))
				for i = 1, r.n do r[i] = tostring(r[i]) end
				return table.concat(r, " ")
			end
			local a, b
			local function f() return a, b end
			local u, v = debug.upvalueid(f, 1), debug.upvalueid(f, 2)
			local t = {[u] = "first", [v] = "second"}
			local weak = setmetatable({}, {__mode = "k"})
			weak[u] = 1
			collectgarbage()
			return t[debug.upvalueid(f, 1)], t[debug.upvalueid(f, 2)], #t, next({[u] = 1}) == u, weak[u],
				select("#", table.unpack({u, v}))`,
		`local function try(f, ...)
				local r = table.pack(pcall(f, ...))
				for i = 1, r.n do r[i] = tostring(r[i]) end
				return table.concat(r, " ")
			end
			local a, b
			local function f() return a, b end
			local u, v = debug.upvalueid(f, 1), debug.upvalueid(f, 2)
			return try(function() return u + 1 end), try(function() return u.x end), try(function() return u() end),
				try(function() return #u end), try(function() return u < v end), try(function() return u .. "" end),
				try(function() u.x = 1 end), try(math.floor, u), try(string.rep, u), try(setmetatable, u, {}),
				try(rawlen, u), try(next, u), try(coroutine.resume, u), try(table.concat, {u})`,
		`local function try(f, ...)
				local r = table.pack(pcall(f, ...))
				for i = 1, r.n do r[i] = tostring(r[i]) end
				return table.concat(r, " ")
			end
			local a, b
			local function f() return a, b end
			local u, v = debug.upvalueid(f, 1), debug.upvalueid(f, 2)
			local before = getmetatable(u)
			debug.setmetatable(u, {__index = function(x, k) return "light:" .. k end, __len = function() return 7 end,
				__name = "Light", __tostring = function() return "a light one" end, __eq = function() return true end,
				__call = function(x, y) return y end})
			local results = table.pack(u.field, #v, tostring(u), u == v, u(5),
				debug.getmetatable(v) == debug.getmetatable(u), try(math.floor, u), try(function() return u + 1 end))
			debug.setmetatable(u, nil)
			return before, getmetatable(u), table.unpack(results, 1, results.n)`,
		`local function try(f, ...)
				local r = table.pack(pcall(f, ...))
				for i = 1, r.n do r[i] = tostring(r[i]) end
				return table.concat(r, " ")
			end
			local a, b
			local function f() return a, b end
			local u, v = debug.upvalueid(f, 1), debug.upvalueid(f, 2)
			return debug.getuservalue(u), debug.getuservalue(u, 1), debug.getuservalue(u, 2), select("#", debug.getuservalue(u)),
				try(debug.setuservalue, u, {}), try(debug.setuservalue, u), try(debug.setuservalue, 1, 2),
				try(debug.getuservalue), debug.getuservalue({}, 1), debug.getuservalue(1)`,
	}
}
