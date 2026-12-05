package lua

func init() {
	const setup = `local function lines(f)
				local seen = ""
				debug.sethook(function(_, line) seen = seen .. line .. " " end, "l")
				local ok, err = pcall(f)
				debug.sethook()
				return seen .. tostring(err)
			end
			local t = {10, 20}
			local log = ""
			local function closer(name)
				return setmetatable({}, {__close = function(_, e) log = log .. name .. ":" .. tostring(e) .. " " end})
			end
			local function iterate(n, name)
				local i = 0
				return function() i = i + 1 if i <= n then return i end end, nil, nil, closer(name)
			end
			`
	chunks := []string{
		// entering a generic loop does not give the line of its expressions again, and its end
		// is a line of its own, as in the reference.
		`return lines(function()
				for k, v in ipairs(t)
				do
					local x = v
				end
			end), lines(function()
				for k, v in ipairs(t) do
					local x = v
				end
			end), lines(function()
				for k, v in
					ipairs(t)
				do
					local x = v
				end
			end)`,
		`return lines(function()
				for
					k, v
				in
					ipairs(
						t)
				do local x = v
				end
			end), lines(function()
				for k, v in ipairs({})
				do
					local x = v
				end
			end), lines(function()
				for k, v in next, t
				do end
			end), lines(function()
				for i = 1,
					2
				do
					local x = i
				end
			end)`,
		`return lines(function()
				for k, v in ipairs(t)
				do
					if k == 1 then goto continue end
					do break end
					::continue::
				end
			end), lines(function()
				for k, v in pairs({a = 1})
				do
					for i, w in ipairs(t)
					do
						break
					end
				end
			end), lines(function()
				local co = coroutine.wrap(function()
					for k, v in ipairs(t)
					do
						coroutine.yield(k)
					end
				end)
				co() co() co()
			end)`,
		// a break closes the loop's fourth value where the break stands.
		`for i in iterate(3, "a") do if i == 2 then break end end
			for i in iterate(2, "b") do end
			for i in iterate(3, "c") do
				local inner <close> = closer("inner" .. i)
				if i == 2 then break end
			end
			local function early() for i in iterate(3, "d") do if i == 2 then return i end end end
			early()
			for i in iterate(3, "e") do
				for j in iterate(3, "f" .. i) do if j == 2 then break end end
				if i == 2 then goto out end
			end
			::out::
			local caught = select(2, pcall(function() for i in iterate(3, "g") do if i == 2 then error("stop") end end end))
			return log, caught`,
		`local function failing(n)
				local i = 0
				return function() i = i + 1 if i <= n then return i end end, nil, nil,
					setmetatable({}, {__close = function() error("closing fails", 0) end})
			end
			return lines(function()
				for i in failing(3)
				do
					if i == 2 then
						break
					end
				end
				return "after"
			end), lines(function()
				for i in failing(1)
				do
				end
				return "after"
			end)`,
		`local made = {}
			for i = 1, 3 do for k, v in pairs({a = i}) do made[#made + 1] = function() return k, v, i end end end
			local kept = {}
			for k, v in ipairs({"x", "y", "z"}) do
				kept[k] = function() v = v .. "!" return v end
				if k == 2 then break end
			end
			return select(2, made[1]()), select(2, made[3]()), kept[1](), kept[1](), kept[2](), #kept`,
	}
	for index := range chunks {
		chunks[index] = setup + chunks[index]
	}
	conformanceSources["generic loop lines"] = chunks
}
