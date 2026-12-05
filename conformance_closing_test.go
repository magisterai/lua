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
	conformanceSources["load modes"] = []string{
		`return pcall(load, "", "", "B")`, `return pcall(load, "return 1", "=name", "tB")`,
		`return load("return 1", "=name", "t")()`, `return load("return 1", "=name", "x")`,
		`return load("return 1", "=name", "")`,
	}
}
