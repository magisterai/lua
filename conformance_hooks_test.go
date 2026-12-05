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
	conformanceSources["hook table"] = []string{
		// the functions are in a table of the registry whose keys are the threads.
		`debug.sethook()
			local hooks = debug.getregistry()._HOOKKEY
			local empty = next(hooks, "__mode") == nil and next(hooks) == "__mode"
			local function quiet() end
			debug.sethook(quiet, "c")
			local found, entries = false, 0
			for thread, hook in pairs(hooks) do
				entries = entries + 1
				found = found or (type(thread) == "thread" and hook == quiet)
			end
			debug.sethook()
			return type(hooks), getmetatable(hooks) == hooks, hooks.__mode, empty, found, entries,
				hooks[coroutine.running()]`,
		// a function is looked up for each event, so one put there by hand is the one called.
		`local first, second = 0, 0
			debug.sethook(function() first = first + 1 end, "l")
			debug.getregistry()._HOOKKEY[coroutine.running()] = function() second = second + 1 end
			local a = 1
			local b = 2
			debug.sethook()
			return first, second`,
		`debug.sethook(function() end, "l")
			debug.getregistry()._HOOKKEY[coroutine.running()] = "not a function"
			local a = 1
			local function, mask = debug.gethook()
			debug.sethook()
			return function, mask`,
		// a coroutine has the events and count of the thread that made it, and no function.
		`local lines = {}
			debug.sethook(function(event, line) lines[#lines + 1] = line end, "l")
			local co = coroutine.wrap(function()
				local a = 1
				local b = 2
				return debug.gethook()
			end)
			local hook, mask, count = co()
			debug.sethook()
			return table.concat(lines, ","), hook, mask, count`,
		`local lines = {}
			local co = coroutine.create(function()
				local a = 1
				coroutine.yield()
				local b = 2
			end)
			debug.sethook(co, function(event, line) lines[#lines + 1] = line end, "l")
			local own = debug.gethook() == nil
			coroutine.resume(co)
			coroutine.resume(co)
			local hook, mask = debug.gethook(co)
			return table.concat(lines, ","), own, type(hook), mask, debug.getregistry()._HOOKKEY[co] == hook`,
		// a function given with no event is recorded and never called.
		`local calls = 0
			debug.sethook(function() calls = calls + 1 end, "")
			local a = 1
			local hook = debug.gethook()
			local kept = type(debug.getregistry()._HOOKKEY[coroutine.running()])
			debug.sethook()
			return calls, hook, kept, debug.getregistry()._HOOKKEY[coroutine.running()]`,
		// what a call and a return pass, read as variables of the function the event is about.
		`local on, log = false, {}
			debug.sethook(function(event)
				if not on then return end
				local info = debug.getinfo(2, "rS")
				local values = {}
				for index = info.ftransfer, info.ftransfer + info.ntransfer - 1 do
					local name, value = debug.getlocal(2, index)
					values[#values + 1] = name .. "=" .. (type(value) == "function" and "function" or tostring(value))
				end
				local first = info.ftransfer
				if info.what == "C" and event == "return" then first = "?" end
				log[#log + 1] = event .. " " .. info.what .. " " .. first .. " " .. table.concat(values, " ")
			end, "cr")
			local function fixed(a, b) local c = a + b; return c, a, b end
			local function variable(a, ...) return ... end
			local function tail() return variable(20, 10, 0) end
			local function many(...) return ... end
			on = true
			math.max(3, 7)
			select(2, 10, 20, 30, 40)
			fixed(1, 2)
			tail()
			many(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12)
			pcall(fixed, 5, 6)
			on = false
			debug.sethook()
			return table.concat(log, "\n")`,
		`local outside = debug.getinfo(1, "r")
			local other
			debug.sethook(function() other = other or debug.getinfo(1, "r") end, "c")
			math.abs(1)
			debug.sethook()
			return outside.ftransfer, outside.ntransfer, other.ftransfer, other.ntransfer,
				debug.getinfo(print, "r").ftransfer`,
		// a function loaded without its lines gives a line event with no line on entry.
		`local function body()
				local a = 1
				local b = 2
				return b
			end
			local stripped = load(string.dump(body, true))
			local events = {}
			debug.sethook(function(event, line) events[#events + 1] = event .. ":" .. tostring(line) end, "l")
			local result = stripped()
			debug.sethook(nil)
			return result, events[1], #events`,
	}
}
