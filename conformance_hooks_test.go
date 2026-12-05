package lua

func init() {
	// every chunk begins with a function that runs a body under a hook and returns what the hook
	// saw. the statements traced are each on one line: where a statement spans lines the two
	// runtimes place its instructions differently.
	const setup = `local function trace(mask, body)
				local log = {}
				debug.sethook(function(event, line)
					local info = debug.getinfo(2, "nS")
					local entry = event
					if line then entry = entry .. ":" .. line end
					if event ~= "line" then entry = entry .. "(" .. tostring(info.name) .. "," .. info.what .. ")" end
					log[#log + 1] = entry
				end, mask)
				body()
				debug.sethook()
				return table.concat(log, " ")
			end
			local function add(a, b)
				local sum = a + b
				return sum
			end
			local function quiet() end
			`
	chunks := []string{
		`return trace("l", function()
				local x = 1
				local y = add(x, 2)
				for i = 1, 2 do
					y = y + i
				end
				return y
			end)`,
		`return trace("l", function()
				local s = 0
				while s < 2 do s = s + 1 end
				repeat s = s - 1 until s == 0
				if s == 0 then s = 5 else s = 6 end
				for _, v in ipairs({1, 2}) do s = s + v end
				goto done
				do s = -1 end
				::done::
				return s
			end)`,
		`return trace("cr", function() local v = add(1, 2); return math.floor(v) end)`,
		`return trace("crl", function()
				local t = setmetatable({}, {__index = function(_, k) return k end})
				return t.x
			end)`,
		`return trace("r", function() return (pcall(add, 1, 2)) end)`,
		`return trace("c", function() local function tail() return add(1, 1) end return tail() end)`,
		`return trace("cr", function() for word in ("a b"):gmatch("%a") do end end)`,
		`return trace("cr", function() local t <close> = setmetatable({}, {__close = function() end}) end)`,
		`return trace("l", function() return ("x"):rep(100000):len() end)`,
		`local before = debug.gethook()
			debug.sethook(quiet, "crl", 5)
			local hook, mask, count = debug.gethook()
			debug.sethook()
			return before, hook == quiet, mask, count, debug.gethook()`,
		`debug.sethook(quiet, "", 7)
			local hook, mask, count = debug.gethook()
			debug.sethook()
			return hook == quiet, mask, count`,
		`debug.sethook(quiet, "x")
			return debug.gethook()`,
		`return pcall(debug.sethook, print)`,
		`return pcall(debug.sethook, 1, "l")`,
		`return pcall(debug.sethook, print, {})`,
		`return pcall(debug.sethook, print, "l", {})`,
		`local hits = 0
			debug.sethook(function(event) if event == "count" then hits = hits + 1 end end, "", 10)
			for i = 1, 200 do local z = i * 2 end
			debug.sethook()
			return hits > 5`,
		// a coroutine has a hook of its own, and starts with the one of the thread that made it.
		`local co = coroutine.create(function() local a = 1; coroutine.yield(a); local b = 2; return b end)
			local lines = {}
			debug.sethook(co, function(event, line) lines[#lines + 1] = line end, "l")
			coroutine.resume(co)
			local suspended = #lines
			coroutine.resume(co)
			return suspended, #lines, debug.gethook(co) ~= nil, debug.gethook()`,
		`debug.sethook(function() end, "l")
			local inherited = select(2, debug.gethook(coroutine.create(print)))
			debug.sethook()
			return inherited, select(2, debug.gethook(coroutine.create(print)))`,
		// what a hook raises is an error of the code it interrupted, and a hook is not hooked.
		`local raised = 0
			local ok, message = pcall(function()
				debug.sethook(function() raised = raised + 1; if raised == 1 then error("from the hook", 0) end end, "l")
				local a = 1
			end)
			local still = debug.gethook() ~= nil
			debug.sethook()
			return ok, message, still, raised > 1`,
		`local inside, named = 0
			debug.sethook(function(event, line)
				inside = inside + 1
				local info = debug.getinfo(1, "n")
				named = info.namewhat .. ":" .. tostring(info.name)
				local nested = add(1, 2)
			end, "l")
			local a = 1
			debug.sethook()
			return inside, named`,
		`local seen
			debug.sethook(function(event, line) seen = seen or (debug.getinfo(2, "l").currentline == line) end, "l")
			local a = 1
			debug.sethook()
			return seen`,
	}
	for index := range chunks {
		chunks[index] = setup + chunks[index]
	}
	conformanceSources["hooks"] = chunks
}
