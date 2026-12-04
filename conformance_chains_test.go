package lua

func init() {
	// a library function follows __index and __newindex by the rule the interpreter follows.
	conformanceSources["metamethod chains from libraries"] = []string{
		`local t = setmetatable({}, {__index = 5})
			return pcall(function() for i, v in ipairs(t) do end end)`,
		`local inner = setmetatable({}, {__index = true})
			return pcall(table.concat, setmetatable({}, {__index = inner, __len = function() return 2 end}))`,
		`return pcall(string.gsub, "abc", "%w", setmetatable({}, {__index = 7}))`,
		`return pcall(table.insert, setmetatable({}, {__newindex = 3}), 1)`,
		`local computed = setmetatable({}, {__index = function(_, key) return key * 2 end})
			local u = setmetatable({}, {__index = computed})
			return u[21], select("#", table.unpack(u, 1, 3)), table.concat(u, ",", 1, 3)`,
		`local log, store = {}, {}
			local sink = setmetatable({}, {__newindex = function(_, key, value) log[#log + 1] = key .. "=" .. value end})
			local t = setmetatable({}, {__newindex = sink, __index = store, __len = function() return 0 end})
			table.insert(t, "a"); t.x = "b"; rawset(t, "y", 1); t.y = "c"
			return table.concat(log, " "), rawget(t, "x"), t.y`,
		`local depth = setmetatable({}, {})
			getmetatable(depth).__index = depth
			return pcall(function() return depth.missing end)`,
		`local a, b = setmetatable({}, {}), setmetatable({}, {})
			getmetatable(a).__newindex, getmetatable(b).__newindex = b, a
			return pcall(function() a.x = 1 end)`,
	}
}
