package lua

func init() {
	conformanceSources["coroutines"] = []string{
		`local co = coroutine.create(function(a, b) local c = coroutine.yield(a + b); local d, e = coroutine.yield(c * 2)
			return d + e end)
			local r = {}
			for _, args in ipairs{{1, 2}, {10}, {3, 4}, {}} do
				local results = table.pack(coroutine.resume(co, table.unpack(args)))
				r[#r + 1] = tostring(results[1]) .. ":" .. tostring(results[2]) .. ":" .. results.n .. ":" .. coroutine.status(co)
			end
			return table.concat(r, " ")`,
		`local gen = coroutine.wrap(function() for i = 1, 3 do coroutine.yield(i) end end)
			return gen(), gen(), gen(), gen(), pcall(gen)`,
		`return type(coroutine.create(print)), tostring(coroutine.create(print)):match("^thread: ") ~= nil,
			coroutine.status(coroutine.create(print)), coroutine.isyieldable(), select(2, coroutine.running())`,
		`local co = coroutine.create(function() error("boom") end); local ok, message = coroutine.resume(co)
			return ok, message, coroutine.status(co), coroutine.resume(co)`,
		`local co = coroutine.create(function() error({code = 7}) end); local ok, value = coroutine.resume(co)
			return ok, type(value), value.code`,
		`local co = coroutine.wrap(function() error("inside") end); return pcall(co)`,
		`local co = coroutine.wrap(function() error({}) end); local ok, value = pcall(co); return ok, type(value)`,
		`local co; co = coroutine.create(function() return coroutine.status(co), coroutine.running() == co,
			coroutine.isyieldable(), select(2, coroutine.running()) end); return coroutine.resume(co)`,
		`local outer; local inner = coroutine.create(function() return coroutine.status(outer) end)
			outer = coroutine.create(function() return coroutine.resume(inner) end); return coroutine.resume(outer)`,
		`local co = coroutine.create(function() return pcall(function() local x = coroutine.yield(1);
			error("after " .. x) end) end)
			return coroutine.resume(co), coroutine.resume(co, "resume")`,
		`local co = coroutine.wrap(function() local t = setmetatable({}, {__index = function(_,
				k) return coroutine.yield(k) end})
			return t.first .. t.second end); return co(), co("a"), co("b")`,
		`local co = coroutine.wrap(function() for k in (function() return coroutine.yield("iter") end) do return k end end)
			return co(), co("value")`,
		`local co = coroutine.wrap(function() local t = setmetatable({}, {__add = function(a,
				b) return coroutine.yield(b) end,
			__lt = function() return coroutine.yield("lt") end, __concat = function() return coroutine.yield("cat") end,
			__call = function(self, x) return coroutine.yield(x) end, __len = function() return coroutine.yield("len") end,
			__eq = function() return coroutine.yield("eq") end, __newindex = function(_, k, v) coroutine.yield(k) end,
			__unm = function() return coroutine.yield("unm") end})
			local out = {t + 5, t < t, t .. "x", t("call"), #t, t == setmetatable({}, getmetatable(t)), -t}
			t.key = 1
			return table.concat({tostring(out[1]), tostring(out[2]), out[3], out[4], out[5], tostring(out[6]), out[7]}, ",") end)
			local seen = {}
			local v = co(); while true do seen[#seen + 1] = tostring(v); if #seen > 8 then break end
				local n = #seen; v = co(n == 2 and true or n == 6 and true or "r" .. n) end
			return table.concat(seen, " "), v`,
		`local co = coroutine.wrap(function() table.sort({3, 2, 1}, function(a, b) coroutine.yield(); return a < b end) end)
			return pcall(co)`,
		`local co = coroutine.wrap(function() return ("x"):gsub(".", function() coroutine.yield() end)
			end); return pcall(co)`,
		`return pcall(coroutine.yield, 1)`, `return pcall(coroutine.resume, 5)`, `return pcall(coroutine.create, 5)`,
		`return pcall(coroutine.wrap)`, `return pcall(coroutine.status, {})`, `return pcall(coroutine.close, 1)`,
		`return coroutine.resume(coroutine.running())`, `local co = coroutine.create(function() end)
			coroutine.resume(co); return coroutine.resume(co)`,
		`local co; co = coroutine.create(function() return coroutine.resume(co) end); return coroutine.resume(co)`,
		`local co; co = coroutine.wrap(function() return co() end); return pcall(co)`,
		`local co = coroutine.create(function() coroutine.yield() end); coroutine.resume(co)
			return coroutine.close(co), coroutine.status(co), coroutine.close(co), coroutine.resume(co)`,
		`local log = ""; local co = coroutine.create(function()
				local a <close> = setmetatable({}, {__close = function(_, e) log = log .. "a:" .. tostring(e) .. " " end})
				local b <close> = setmetatable({}, {__close = function(_, e) log = log .. "b:" .. tostring(e) .. " " end})
				coroutine.yield() end)
			coroutine.resume(co); return coroutine.close(co), log, coroutine.status(co)`,
		`local co = coroutine.create(function()
				local a <close> = setmetatable({}, {__close = function() error("in close", 0) end}); coroutine.yield() end)
			coroutine.resume(co); return coroutine.close(co), coroutine.status(co)`,
		`local log = ""; local co = coroutine.create(function()
				local a <close> = setmetatable({}, {__close = function(_, e) log = log .. tostring(e) end}); error("fail", 0) end)
			return coroutine.resume(co), log, coroutine.close(co)`,
		`local co; co = coroutine.create(function() return pcall(coroutine.close, co) end); return coroutine.resume(co)`,
		`return pcall(coroutine.close, coroutine.running())`,
		`local function gen(n) return coroutine.wrap(function() for i = 1, n do coroutine.yield(i) end end) end
			local total = 0; for v in gen(100) do total = total + v end; return total`,
		`local function producer() return coroutine.create(function() for i = 1, 4 do coroutine.yield("item" .. i) end
			return "done" end) end
			local p, out = producer(), {}
			while true do local ok, v = coroutine.resume(p); out[#out + 1] = v;
			if coroutine.status(p) == "dead" then break end end
			return table.concat(out, ","), coroutine.status(p)`,
		`local co = coroutine.wrap(function(...) local args = {...};
			while true do args = {coroutine.yield(#args, ...)} end end)
			return co(1, 2, 3), co(), co(nil, nil)`,
		`local up; local co = coroutine.wrap(function() local x = 1; up = function() x = x + 1; return x end
			coroutine.yield(); return x end); co(); return up(), up(), co(), up()`,
		`local depth = 0; local function nest(n) if n == 0 then return coroutine.yield("bottom") end
			return coroutine.wrap(nest)(n - 1) end
			return pcall(coroutine.wrap(nest), 3)`,
		`local function recurse(n) local co = coroutine.create(recurse); return coroutine.resume(co, n + 1) end
			local ok, a, b = recurse(1); local function last(...) return (select(-1, ...)) end
			return last(recurse(1))`,
		`local co = coroutine.create(function() local t = {}; t.x.y = 1 end); return coroutine.resume(co)`,
		`local co = coroutine.wrap(function() coroutine.yield(coroutine.isyieldable()); return coroutine.isyieldable() end)
			return co(), co(), coroutine.isyieldable()`,
		`local t = setmetatable({}, {__mode = "k"}); local co = coroutine.create(print); t[co] = 1; co = nil
			collectgarbage(); return next(t)`,
		`local co = coroutine.create(function() coroutine.yield() end); local t = {[co] = "value"}; coroutine.resume(co)
			return t[co], co == co, rawequal(co, coroutine.create(print)), #{co}`,
		`local co = coroutine.wrap(function() return xpcall(function() coroutine.yield("y"); error("e", 0) end,
			function(m) return "handled " .. m end) end); return co(), co()`,
		`local co = coroutine.wrap(function() local ok, e = pcall(error, "direct"); coroutine.yield(e)
			return select("#", coroutine.yield()) end); return co(), co(), co(1, nil, nil)`,
		`local co = coroutine.wrap(coroutine.yield); return co(1, 2), co(3, 4)`,
		`local log = ""; local gen = coroutine.wrap(function()
				local a <close> = setmetatable({}, {__close = function(_, e) log = log .. "closed:" .. tostring(e) end})
				error("stop", 0) end)
			return pcall(gen), log`,
		`local co; co = coroutine.create(function()
				local x <close> = setmetatable({}, {__close = function() coroutine.close(co) end}); coroutine.yield(20) end)
			local a, b = coroutine.resume(co); local c, d = coroutine.close(co); return a, b, c, d, coroutine.status(co)`,
		`local x = 0; local co = coroutine.create(function()
				local y <close> = setmetatable({}, {__close = function(_, e) x = e + 100; error(200, 0) end})
				local z <close> = setmetatable({}, {__close = function(_, e) error(111, 0) end})
				coroutine.yield() end)
			coroutine.resume(co); local a, b = coroutine.close(co); return a, b, x, coroutine.close(co)`,
		`local co = coroutine.create(string.rep); return coroutine.resume(co, "ab", 3)`,
	}
}
