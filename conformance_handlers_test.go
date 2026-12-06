package lua

func init() {
	// an xpcall message handler is called where the error is raised, before anything is unwound.
	conformanceSources["message handlers"] = []string{
		// a pcall in between has no handler, and the handler still sees what follows it.
		`local seen = {}
			local ok, message = xpcall(function()
				local inner, e = pcall(error, "inner")
				seen[#seen + 1] = e
				error("outer", 0)
			end, function(m) seen[#seen + 1] = "handled " .. m; return m end)
			return ok, message, table.concat(seen, ",")`,
		`local calls = 0
			local ok, message = xpcall(error, function(m)
				calls = calls + 1
				if calls < 3 then error("again" .. calls, 0) end
				return "settled " .. tostring(m)
			end, "first")
			return ok, message, calls`,
		`local ok, message = xpcall(error, function(m) error("again", 0) end)
			return ok, message`,
		// variables are closed after the handler, with what it returned.
		`local order = {}
			local ok, message = xpcall(function()
				local c <close> = setmetatable({}, {__close = function(_, e) order[#order + 1] = "close:" .. tostring(e) end})
				error("boom", 0)
			end, function(m) order[#order + 1] = "handler:" .. m; return "changed" end)
			return ok, message, table.concat(order, " ")`,
		`local order = {}
			local ok, message = xpcall(function()
				local c <close> = setmetatable({}, {__close = function() error("in close", 0) end})
				error("first", 0)
			end, function(m) order[#order + 1] = m; return "h:" .. m end)
			return ok, message, table.concat(order, " ")`,
		`local ok1, wrapped = xpcall(function()
				local co = coroutine.wrap(function() error("in co", 0) end); co()
			end, function(m) return "wrapped:" .. m end)
			local ok2, resumed, message = xpcall(function()
				return coroutine.resume(coroutine.create(function() error("in co", 0) end))
			end, function(m) return "never" end)
			return ok1, wrapped, ok2, resumed, message`,
		`return xpcall(error, function(m) return type(m) end, {})`,
		`return xpcall(error, function(m) return m end, nil)`,
		`return xpcall(error, function(m) return nil end, "x")`,
		`return xpcall(function() local function g() error("lvl2", 2) end g() end, function(m) return m end)`,
		// a handler called from inside a library function that a script's function failed under.
		`local log = {}
			local ok, message = xpcall(function()
				return pcall(table.sort, {3, 2, 1}, function() error("caught by pcall", 0) end), error("then this", 0)
			end, function(m) log[#log + 1] = m; return m end)
			return ok, message, #log, log[1]`,
		// an error raised with no value reaches its handler as nil, and is given a value after.
		`return xpcall(error, function(m) return type(m) end)`,
		`return xpcall(error, function(m) return m end)`,
		`return xpcall(error, function(m) return m == nil and "there was none" or m end, nil)`,
		`return pcall(error), pcall(error, nil), select("#", pcall(error))`,
		`return xpcall(coroutine.wrap(error), function(m) return type(m) end)`,
		`local seen
			local ok, message = pcall(function()
				local held <close> = setmetatable({}, {__close = function(_, problem) seen = problem end})
				error()
			end)
			return ok, message, seen`,
		`local routine = coroutine.create(function()
				local held <close> = setmetatable({}, {__close = function(_, problem) error(problem) end})
				error()
			end)
			return coroutine.resume(routine)`,
	}
}
