package lua

func init() {
	conformanceSources["numeric loops over strings"] = []string{
		`local a = 0; for i = "10", "1", "-2" do a = a + 1 end; return a`,
		`local seen = {}; for i = "1", 2 do seen[#seen + 1] = math.type(i) .. " " .. i end
			return table.concat(seen, ";")`,
		`local seen = {}; for i = 1, "2.5" do seen[#seen + 1] = math.type(i) .. " " .. i end
			return table.concat(seen, ";")`,
		`local seen = {}; for i = 1, 3, "1" do seen[#seen + 1] = math.type(i) .. " " .. i end
			return table.concat(seen, ";")`,
		`local seen = {}; for i = "0x10", 17 do seen[#seen + 1] = math.type(i) .. " " .. i end
			return table.concat(seen, ";")`,
		`local seen = {}; for i = 1.0, "3" do seen[#seen + 1] = math.type(i) .. " " .. i end
			return table.concat(seen, ";")`,
		`local seen = {}; for i = 1, " 3 " do seen[#seen + 1] = math.type(i) .. " " .. i end
			return table.concat(seen, ";")`,
		`local seen = {}; for i = "3", 1, -1 do seen[#seen + 1] = i end; return table.concat(seen, ";")`,
		`local count = 0; for i = 1, "1e2" do count = count + 1 end; return count`,
		`local count = 0; for i = "5", "4" do count = count + 1 end; return count`,
		`return pcall(function() for i = "a", 2 do end end)`,
		`return pcall(function() for i = 1, "z" do end end)`,
		`return pcall(function() for i = 1, 2, "z" do end end)`,
		`return pcall(function() for i = 1, {} do end end)`,
		`return pcall(function() for i = "1", 2, "0" do end end)`,
		`return pcall(function() for i = "", 2 do end end)`,
		`return pcall(function() for i = 1, 2, "" do end end)`,
		`return pcall(function() for i = "1", {}, "x" do end end)`,
		`local limit = setmetatable({}, {__index = function() return 1 end, __tostring = function() return "3" end})
			return pcall(function() for i = 1, limit do end end)`,
	}
	conformanceSources["__pairs"] = []string{
		`local t = setmetatable({}, {__pairs = function(x) return 1, 2 end})
			return select("#", pairs(t)), pairs(t)`,
		`local t = setmetatable({}, {__pairs = function(x) return 1, 2, 3, 4, 5, 6 end})
			return select("#", pairs(t)), pairs(t)`,
		`local t = setmetatable({}, {__pairs = function(x) end})
			return select("#", pairs(t)), pairs(t)`,
		`local t = setmetatable({10, 20, 30}, {__pairs = function(x)
				local step = coroutine.yield("in the handler")
				return function(t, i) if i > 1 then return i - step, t[i - step] end end, x, #x + 1
			end})
			local co = coroutine.wrap(function()
				local seen = {}
				for index, value in pairs(t) do seen[#seen + 1] = value end
				return table.concat(seen, ",")
			end)
			return co(), co(1)`,
		`local closed = false
			local t = setmetatable({1, 2}, {__pairs = function(x)
				return next, x, nil, setmetatable({}, {__close = function() closed = true end})
			end})
			local count = 0
			for key in pairs(t) do count = count + 1 end
			return count, closed`,
		`return pcall(pairs, setmetatable({}, {__pairs = function() error("in the handler", 0) end}))`,
		`return pcall(pairs, setmetatable({}, {__pairs = 5}))`,
		`local called = setmetatable({}, {__call = function(self, t) return "called", t ~= nil end})
			return pairs(setmetatable({}, {__pairs = called}))`,
		`local t = setmetatable({}, {__pairs = function(x, extra) return x ~= nil, extra, select("#", extra) end})
			return pairs(t, "ignored")`,
		`local t = setmetatable({}, {__pairs = function(x) return debug.traceback("handler", 1) end})
			return (pairs(t)):match("^.-in main chunk")`,
	}
	conformanceSources["hidden variables of a loop"] = []string{
		`local function names()
				local found = {}
				for index = 1, 20 do
					local name, value = debug.getlocal(2, index)
					if not name then break end
					if name ~= "(temporary)" then
						found[#found + 1] = name .. "=" .. tostring(value):gsub("^(%a+): .*", "%1")
					end
				end
				return table.concat(found, " ")
			end
			local seen = {}
			for i = 2, 3 do local inner = i; seen[#seen + 1] = names() end
			for k, v in pairs({p = 1}) do seen[#seen + 1] = names() end
			for k in pairs(setmetatable({}, {__pairs = function(t)
				return function(_, last) if not last then return 1 end end, t, nil, setmetatable({}, {__close = function() end})
			end})) do seen[#seen + 1] = names() end
			return table.unpack(seen)`,
	}
}
