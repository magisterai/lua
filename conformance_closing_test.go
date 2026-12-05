package lua

func init() {
	const setup = `local function closer(handler) return setmetatable({}, {__close = handler}) end
			`
	chunks := []string{
		`local counts = {}
			do local a <close> = closer(function(...) counts[#counts + 1] = select("#", ...) end) end
			pcall(function() local a <close> = closer(function(...) counts[#counts + 1] = select("#", ...) end); error("e") end)
			local function returns()
				local a <close> = closer(function(...) counts[#counts + 1] = select("#", ...) end)
				return 1
			end
			returns()
			for i = 1, 1 do local a <close> = closer(function(...) counts[#counts + 1] = select("#", ...) end); break end
			local co = coroutine.wrap(function()
				local a <close> = closer(function(...) counts[#counts + 1] = select("#", ...) end)
				coroutine.yield()
			end)
			co(); co()
			return table.unpack(counts)`,
		`local seen
			pcall(function() local a <close> = closer(function(self, ...) seen = select("#", ...) .. ":" .. tostring(...) end)
				error("raised", 0) end)
			return seen`,
		`local co = coroutine.create(function()
				local a <close> = closer(function(...) seen = select("#", ...) end)
				coroutine.yield()
			end)
			coroutine.resume(co)
			return coroutine.close(co), seen`,
		`local callers = {}
			local function note(self, message)
				callers[#callers + 1] = tostring(debug.getinfo(2, "n").name) .. ":" .. tostring(message)
			end
			local function fails()
				local x <close> = closer(function(...) note(...) error("@x", 0) end)
				local y <close> = closer(function(...) note(...) error("@y", 0) end)
				local z <close> = closer(function(...) note(...) error("@z", 0) end)
				error("first", 0)
			end
			local ok, message = pcall(fails)
			return ok, message, table.unpack(callers)`,
		`local levels
			local function count()
				local depth = 0
				while debug.getinfo(depth + 1, "l") do depth = depth + 1 end
				return depth
			end
			local function deep(n)
				if n == 0 then error("at the bottom", 0) end
				return (deep(n - 1))
			end
			local function guarded()
				local a <close> = closer(function() levels = count() end)
				deep(20)
			end
			local outside = count()
			pcall(guarded)
			return levels - outside`,
		`local trace
			local function guarded()
				local a <close> = closer(function() trace = debug.traceback("closing", 1) end)
				local function inner() error("raised") end
				inner()
			end
			pcall(guarded)
			return trace:match("^.-in main chunk")`,
		`local where
			local function guarded()
				local a <close> = closer(function() where = select(2, pcall(error, "positioned", 2)) end)
				error("raised")
			end
			pcall(guarded)
			return where`,
		`local name
			local function guarded()
				local mine = "a local of the function that failed"
				local a <close> = closer(function() name = debug.getlocal(2, 1) end)
				error("raised")
			end
			pcall(guarded)
			return name`,
		`local inner
			local function guarded()
				local a <close> = closer(function()
					pcall(function()
						local b <close> = closer(function() inner = debug.getinfo(2, "n").name end)
						error("second")
					end)
				end)
				error("first")
			end
			return pcall(guarded), inner`,
		`local caller
			local function returns()
				local a <close> = closer(function() caller = debug.getinfo(2, "n").name end)
				return 1
			end
			returns()
			return caller`,
	}
	for index := range chunks {
		chunks[index] = setup + chunks[index]
	}
	conformanceSources["closing"] = chunks
	// a handler is a function of its coroutine like any other while an error unwinds: it can
	// yield, and what it raises goes to the protected call that is closing.
	unwinding := []string{
		`local log = {}
			local co = coroutine.wrap(function()
				local function body(err)
					local z <close> = closer(function(_, message)
						log[#log + 1] = "z:" .. tostring(message)
						coroutine.yield("z")
						return 100, 200
					end)
					local y <close> = closer(function(_, message)
						log[#log + 1] = "y:" .. tostring(message)
						coroutine.yield("y")
						if err then error(err + 20, 0) end
					end)
					local x <close> = closer(function(_, message)
						log[#log + 1] = "x:" .. tostring(message)
						coroutine.yield("x")
						return 100, 200
					end)
					if err == 10 then error(err, 0) else return 10, 20 end
				end
				coroutine.yield(pcall(body, nil))
				coroutine.yield(pcall(body, 1))
				return pcall(body, 10)
			end)
			local out = {}
			for step = 1, 12 do
				for _, value in ipairs(table.pack(co())) do out[#out + 1] = tostring(value) end
			end
			return table.concat(out, " "), table.concat(log, " ")`,
		`local levels = {}
			local co = coroutine.wrap(function()
				local function body()
					local a <close> = closer(function()
						coroutine.yield("in handler")
						levels[#levels + 1] = debug.getinfo(2, "n").name
						levels[#levels + 1] = debug.traceback("t", 1):match("^.-in function <"):gsub("%d+", "N")
					end)
					error("raised", 0)
				end
				return pcall(body)
			end)
			return co(), select("#", co()), table.unpack(levels)`,
		`local co = coroutine.create(function()
				local outer <close> = closer(function(_, message) coroutine.yield("outer", message) end)
				local function body()
					local inner <close> = closer(function(_, message)
						local nested <close> = closer(function(_, again) coroutine.yield("nested", again) end)
						coroutine.yield("inner", message)
						error("from inner", 0)
					end)
					error("first", 0)
				end
				local ok, message = pcall(body)
				coroutine.yield("caught", message)
				error("last", 0)
			end)
			local out = {}
			for step = 1, 6 do
				local results = table.pack(coroutine.resume(co))
				for index = 1, results.n do out[#out + 1] = tostring(results[index]) end
			end
			return table.concat(out, " "), coroutine.status(co), coroutine.close(co)`,
		`local co = coroutine.create(function()
				local function body()
					local kept <close> = closer(function(_, message) log = "kept:" .. tostring(message) end)
					local waits <close> = closer(function() coroutine.yield("waiting") end)
					error("first", 0)
				end
				return pcall(body)
			end)
			local a, b = coroutine.resume(co)
			return a, b, coroutine.status(co), coroutine.close(co), log, coroutine.status(co)`,
		`local handled = {}
			local function handler(message) handled[#handled + 1] = message; return "handled " .. message end
			local co = coroutine.wrap(function()
				return xpcall(function()
					local a <close> = closer(function() coroutine.yield() error("in a", 0) end)
					local b <close> = closer(function() error("in b", 0) end)
					error("first", 0)
				end, handler)
			end)
			co()
			return select("#", co()), table.concat(handled, ","), co == nil`,
		`local out = {}
			local co = coroutine.wrap(function()
				for round = 1, 3 do
					out[#out + 1] = tostring(select(2, pcall(function()
						local a <close> = closer(function(_, message)
							coroutine.yield(round)
							error(message .. "+", 0)
						end)
						local b <close> = closer(function(_, message) error(message .. "!", 0) end)
						error("e" .. round, 0)
					end)))
				end
				return "done"
			end)
			return co(), co(), co(), co(), table.concat(out, " ")`,
		`local function new(what)
				return coroutine.create(function()
					local var <close> = closer(function()
						if what == "yield" then coroutine.yield() elseif what == "error" then error(200, 0) end
						closed = what
					end)
					string.gsub("a", "a", function()
						reached = coroutine.isyieldable()
						return pcall(pcall, function() coroutine.close() unreachable = true end)
					end)
					unreachable = true
				end)
			end
			local out = {}
			for _, what in ipairs{"return", "error", "yield"} do
				local co = new(what)
				local ok, message = coroutine.resume(co)
				out[#out + 1] = what .. ":" .. tostring(ok) .. ":" .. tostring(message) .. ":" .. coroutine.status(co)
			end
			return table.concat(out, " "), closed, reached, unreachable`,
		`local co = coroutine.wrap(function()
				local t = setmetatable({}, {__index = function() coroutine.close() end})
				local guard <close> = closer(function(_, message) noted = tostring(message) end)
				return t.field
			end)
			return select("#", co()), noted`,
		`local co = coroutine.create(function()
				local clo <close> = closer(function() error(134, 0) end)
				xpcall(coroutine.yield, function() return "from the handler" end)
			end)
			coroutine.resume(co)
			return coroutine.close(co)`,
		`local order = {}
			local function body()
				local a <close> = closer(function(_, message) order[#order + 1] = "a:" .. message end)
				local b <close> = closer(function(_, message)
					order[#order + 1] = "b:" .. message
					local ok, inner = pcall(function()
						local c <close> = closer(function(_, again)
							order[#order + 1] = "c:" .. again
							error("from c", 0)
						end)
						error("inside b", 0)
					end)
					order[#order + 1] = "b caught:" .. inner
					error("from b", 0)
				end)
				error("first", 0)
			end
			return pcall(body), table.concat(order, " ")`,
	}
	unwinding = append(unwinding, `local co = coroutine.wrap(function()
				return pcall(function()
					local a <close> = closer(function() coroutine.yield() collectgarbage() end)
					error({tag = "kept"})
				end)
			end)
			co(); collectgarbage(); collectgarbage()
			local ok, value = co()
			return ok, type(value), value.tag`)
	for index := range unwinding {
		unwinding[index] = setup + unwinding[index]
	}
	conformanceSources["closing while unwinding"] = unwinding
	conformanceSources["load modes"] = []string{
		`return pcall(load, "", "", "B")`, `return pcall(load, "return 1", "=name", "tB")`,
		`return load("return 1", "=name", "t")()`, `return load("return 1", "=name", "x")`,
		`return load("return 1", "=name", "")`,
	}
}
