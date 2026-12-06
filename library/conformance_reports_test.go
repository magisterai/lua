package library

// each chunk is a problem that was reported against another Lua runtime written in Go, Shopify's
// go-lua, by the number of its report there. none of them was a problem here; the chunks keep it so.
func init() {
	conformanceSources["problems reported against go-lua"] = []string{
		// 23, 80, 81: a traversal reaches every key, and one inside another does not disturb it
		`local set = {}
			function set:new(list)
				local this = setmetatable({}, self)
				self.__index = self
				for _, value in ipairs(list) do this[value] = true end
				return this
			end
			set.__tostring = function(members)
				local keys = {}
				for key in pairs(members) do keys[#keys + 1] = key end
				table.sort(keys)
				return "{" .. table.concat(keys, ", ") .. "}"
			end
			return tostring(set:new{2, 5, 7}), tostring(set:new{3, 9, 27}), tostring(set:new{2, 3, 16})`,
		`local t, visits = {true, true, true}, 0
			for outer in pairs(t) do
				visits = visits + 1
				for inner in pairs(t) do visits = visits + 1 end
			end
			return visits`,
		`local t, count, walked = {}, 0, 0
			for index = 1, 5000 do t["k" .. index] = index; t[index] = index end
			for key, value in pairs(t) do count = count + 1 end
			local key = next(t)
			while key do walked = walked + 1; key = next(t, key) end
			return count, walked`,
		// 45: a table is compared with nil without a handler being asked
		`return {} == nil, nil == {}, {} ~= nil, setmetatable({}, {__eq = function() return true end}) == nil`,
		// 46: a chunk returns the results of a call as they are
		`function add(a, b) return a + b end
			return load("return add(1, 2)")(), load("local sum = add(1, 2) return sum")()`,
		// 50: concatenations in a constructor whose operands come from a handler
		`local source = setmetatable({}, {__index = function(self, key) return "ASD" end})
			local list = {"a " .. source.A .. " a", "b " .. source.B .. " b"}
			return list[1], list[2], "c " .. source.C`,
		// 52: a variable the environment does not have
		`return os.getenv("A_VARIABLE_NO_ENVIRONMENT_HAS_1234")`,
		// 90, 91: fields of a date outside their ranges are carried over
		`local start = os.time{year = 2020, month = 1, day = 1, hour = 0}
			return os.time{year = 2020, month = 13, day = 32, hour = 25, min = 61, sec = 61} - start,
				os.time{year = 2021, month = 0, day = 0, hour = 12} - start, #os.date("%y.%m.%d"),
				os.time{year = 2000, month = 2, day = 30, hour = 12} - os.time{year = 2000, month = 3, day = 1, hour = 12}`,
		`local date = {year = 2020, month = 14, day = -3, hour = 12}
			os.time(date)
			return date.year, date.month, date.day, date.yday, date.wday`,
		// 110: an integer wider than 32 bits in a format
		`return string.format("%012d", 34567890121111), string.format("%d", 2^53),
			string.format("%5.2f|%x|%c", 3.14159, 255, 65), string.format("%d", math.maxinteger)`,
		// 148: the remainder has the sign of the divisor, whatever the operands are made of
		`local a, b, c, d = -3, 2, 3, -2
			return -3 % 2, a % b, "-3" % b, c % d, math.fmod(a, b), 3.5 % -2, -3.5 % 2, a % -b, 5 % math.huge,
				-5 % math.huge, 5.0 % -math.huge, a % 0.0 ~= a % 0.0, math.mininteger % -1, math.mininteger // -1,
				7 // -2, -7 // 2, 7.0 // -2, select(2, pcall(function() return a % 0 end))`,
		// 17, 24: what a missing module and a chunk that does not compile say
		`return select(2, pcall(require, "no.such.module")):match("^[^\n]*")`,
		`local messages = {}
			for _, source in ipairs{"local re = require('x')\n\nderp!\n", "x = = 2", "for i = 1 do end", "x = 'abc",
				"if x then", "x = }", "local 1 = 2", "goto nowhere", "break", "x = 1 +", "f(", "return return"} do
				messages[#messages + 1] = select(2, load(source))
			end
			return table.concat(messages, "\n")`,
		// 22: a chunk loaded from text is named by the start of its first line
		`local source = 'config("domain")\n\nstep = {}\nstep.initiate = function(previous)\n' ..
				'\treturn get(config.domain)\nend\n'
			return select(2, pcall(load(source .. string.rep("-- padding\n", 20)))),
				select(2, pcall(load("error('x')", "=named"))), select(2, pcall(load("error('x')", "@file.lua"))),
				select(2, pcall(load("local t = nil; return t.x"))),
				select(2, pcall(load("error('x')", "@" .. string.rep("directory/", 12) .. "file.lua")))`,
		// 64: a table with weak values lets them go
		`local weak = setmetatable({}, {__mode = "v"})
			weak[1], weak[2] = {}, "kept"
			collectgarbage()
			collectgarbage()
			return weak[1], weak[2]`,
		// 119: the type of each kind of value
		`return type({}), type(function() end), type(print), type(nil), type(setmetatable({}, {__call = print}))`,
		// 142: patterns
		`local words = {}
			for word in ("one two  three"):gmatch("%a+") do words[#words + 1] = word end
			return ("a  b \t c"):gsub("%s+", ""), ("abc 123 def"):match("(%d+)"),
				("k=v, x=y"):gsub("(%w+)=(%w+)", "%2=%1"), ("hello"):find("l+"), table.concat(words, "|")`,
	}
}
