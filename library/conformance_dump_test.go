package library

func init() {
	// a function written out by string.dump and read back by load.
	conformanceSources["dumped functions"] = []string{
		`local f = load(string.dump(function() return 1 end), nil, "b", {})
			return type(f), f()`,
		`local x = string.dump(load("x = 1; return x"))
			local a = load(x, nil, "b")
			local result, global = a(), _G.x
			_G.x = nil
			return result, global, load(x, nil, "t")`,
		`return load("return 1", nil, "b")`,
		`return pcall(string.dump, print)`,
		`return pcall(string.dump, 1)`,
		`return pcall(string.dump)`,
		// upvalues are new: the first is the environment, the rest nil.
		`local a, b = 20, 30
			local x = load(string.dump(function(x)
				if x == "set" then a = 10 + b; b = b + 1 else return a end
			end), "", "b", nil)
			local first = x()
			local name1 = debug.setupvalue(x, 1, "hi")
			local second = x()
			local name2 = debug.setupvalue(x, 2, 13)
			local none = debug.setupvalue(x, 3, 10)
			x("set")
			local third = x()
			x("set")
			return first, name1, second, name2, none, third, x(), a, b`,
		`XX = 123
			local x
			local function h() local y = x; return XX end
			local d = load(string.dump(h), "", "b")
			local name1, name2 = debug.getupvalue(d, 1), debug.getupvalue(d, 2)
			local environment = select(2, debug.getupvalue(d, 1)) == _G
			debug.setupvalue(d, 2, _G)
			return name1, name2, environment, d()`,
		`local source = [[
				return function(x)
					return function(y)
						return function(z) return x + y + z end
					end
				end
			]]
			local a = load(string.dump(load(source, "read", "t")), "ignored", "b")
			return a()(2)(3)(10), debug.getinfo(a, "S").short_src`,
		// every kind of constant and statement survives.
		`local f = load(string.dump(function(...)
				local t <close> = setmetatable({}, {__close = function() end})
				local total = 0
				for i = 1, 3 do total = total + i end
				for k, v in pairs({a = 1.5, b = 2}) do total = total + v end
				local s = "zero\0byte" .. #"long constant that is not short at all, to be sure of it"
				goto done
				do total = -1 end
				::done::
				return total, s, 0x7fffffffffffffff, -0.0 == 0.0, 1e308 * 10, select("#", ...), nil, true, ...
			end))
			return f("x", "y")`,
		// a stripped function runs, and says where it is with question marks.
		`local f = load(string.dump(function(a) return a + 1 end, true))
			return f(3), pcall(f, {})`,
		`local f = load(string.dump(function() local a; a = {}; return a + 2 end, true))
			return pcall(f)`,
		`local f = load(string.dump(function() error("raised") end, true))
			return pcall(f)`,
		`local up
			local stripped = load(string.dump(function(a, b) return up end, true))
			local i = debug.getinfo(stripped, "Slu")
			return i.source, i.short_src, i.linedefined, i.lastlinedefined, i.currentline, i.what, i.nups, i.nparams,
				i.isvararg, debug.getlocal(stripped, 1), (debug.getupvalue(stripped, 1))`,
		`local up
			local kept = load(string.dump(function(a, b) local c = a; return up end))
			local i = debug.getinfo(kept, "Su")
			return i.short_src, i.linedefined, i.lastlinedefined, i.what, i.nups, i.nparams,
				debug.getlocal(kept, 1), debug.getlocal(kept, 2), (debug.getupvalue(kept, 1))`,
		// what is not a chunk this function wrote is refused.
		`local x = string.dump(function() return 1 end)
			return (load(x:sub(1, -2))), (load(x:sub(1, 10))), (load("\27Lua")), (load("\27")),
				(load(x:sub(1, 20) .. "!" .. x:sub(22))), load(x)()`,
		`local x = string.dump(function() return "in pieces" end)
			local position = 0
			return load(function()
				position = position + 1
				return position <= #x and x:sub(position, position) or nil
			end)()`,
		`local dump = string.dump(function() end)
			return dump:sub(1, 4) == "\27Lua", string.unpack("B", dump, 5), #string.dump(function() end, true) < #dump`,
	}
}
