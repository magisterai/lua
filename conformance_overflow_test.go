package lua

func init() {
	// depths differ from the reference's, whose frames overlap; messages and outcomes do not.
	conformanceSources["overflow"] = []string{
		`local function f() return 1 + f() end; return pcall(f)`,
		`local function f() return 1 + f() end
			for attempt = 1, 4 do assert(not pcall(f)) end; return pcall(f)`,
		`local function f() return 1 + f() end; return xpcall(f, function(message) return "handled: " .. message end)`,
		`local function f() return 1 + f() end; return xpcall(f, f)`,
		`local function f(a, b, c) return 1 + f(a, b, c) end
			return xpcall(f, function(message)
				local ok, inner = pcall(f)
				return tostring(ok) .. " " .. inner .. " | " .. message
			end)`,
		`local function f() local a, b, c, d, e, g, h, i = 1, 2, 3, 4, 5, 6, 7, 8; return 1 + f(a, b, c, d, e, g, h, i) end
			return pcall(f)`,
		`local closed = 0
			local function f() local guard <close> = setmetatable({}, {__close = function() closed = closed + 1 end})
				return 1 + f() end
			local ok, message = pcall(f); return ok, message, closed > 1000`,
		`local function f() return 1 + f() end
			local seen
			local function g() local guard <close> = setmetatable({}, {__close = function(_, message) seen = message end})
				return f() end
			return pcall(g), seen`,
		`local function deep(n) if n > 0 then return 1 + deep(n - 1) end return 0 end; return pcall(deep, 20000)`,
		`local function f() return 1 + f() end
			local co = coroutine.create(f); local ok, message = coroutine.resume(co)
			return ok, message, coroutine.status(co), coroutine.resume(co)`,
		`local function f() return 1 + f() end
			local co = coroutine.wrap(function() return pcall(f) end); return co()`,
		`local function f() return 1 + f() end; return pcall(string.gsub, "x", "x", function() return f() end)`,
		`local function f() return 1 + f() end; return pcall(table.sort, {3, 2, 1}, function() return f() end)`,
		`local function f() return string.gsub("a", ".", f) end; local ok, message = pcall(f)
			return ok, (message:find("stack overflow", 1, true)) ~= nil`,
		`local function f() return pcall(f) end; return select("#", f()) > 100, (select(-1, f()))`,
		`local depth = 0
			local function f() depth = depth + 1; local ok, message = pcall(f)
				if not ok then error(message, 0) end; return ok end
			local ok, message = pcall(f); return ok, message, depth > 150, depth < 250`,
		`local function loop() assert(pcall(loop)) end
			local ok, message = xpcall(loop, loop); return ok, type(message)`,
		`local function f() return xpcall(f, function(message) return "h:" .. message end) end
			return (select(-1, f()))`,
		`return xpcall(error, error)`, `return xpcall(error, function() error("again") end, "first")`,
		`local function handler(n)
				if type(n) ~= "number" then return n elseif n == 0 then return "END" else error(n - 1) end end
			return xpcall(error, handler, 170)`,
		`local function handler(n)
				if type(n) ~= "number" then return n elseif n == 0 then return "END" else error(n - 1) end end
			return xpcall(error, handler, 300)`,
		`local calls = 0
			local ok, message = xpcall(error, function(message) calls = calls + 1; error(message, 0) end, "x")
			return ok, message, calls > 100, calls < 300`,
		`local calls = 0
			return xpcall(error, function(message) calls = calls + 1
				if calls < 3 then error("retry " .. calls, 0) end; return message .. " after " .. calls end, "x")`,
		`local function f(n) local co = coroutine.create(f); local ok, message = coroutine.resume(co); return message end
			return f()`,
		`local count = 0
			local function f() count = count + 1; pcall(1); coroutine.wrap(f)() end
			local ok, message = pcall(f)
			return ok, (message:find("C stack overflow", 1, true)) ~= nil, count > 100, count < 250`,
		`local count, previous = 0, false
			for index = 1, 400 do
				local earlier = previous
				previous = coroutine.create(function()
					local guard <close> = setmetatable({}, {__close = function()
						count = count + 1
						if earlier then assert(coroutine.close(earlier)) end
					end})
					coroutine.yield()
				end)
				assert(coroutine.resume(previous))
			end
			local ok, message = coroutine.close(previous)
			return ok, (message:find("C stack overflow", 1, true)) ~= nil, count > 100, count < 250`,
	}
}
