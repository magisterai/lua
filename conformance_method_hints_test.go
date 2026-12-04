package lua

func init() {
	// one instruction looks a method up many times while the tables it remembers change.
	conformanceSources["method hints"] = []string{
		`local A = {}; A.__index = A; function A:m() return "A" end
			local B = setmetatable({}, A); B.__index = B
			local o, out = setmetatable({}, B), {}
			for step = 1, 14 do
				out[#out + 1] = tostring(o.m and o:m())
				if step == 2 then function B:m() return "B" end end
				if step == 4 then B.m = nil end
				if step == 6 then o.m = function() return "own" end end
				if step == 8 then o.m = nil; A.m = nil end
				if step == 10 then A.__index = function(_, key) return function() return "computed " .. key end end end
				if step == 12 then B.__index = nil end
			end
			return table.concat(out, " ")`,
		`local class = {}; class.__index = class
			local o, out = setmetatable({}, class), {}
			for step = 1, 40 do
				class["method" .. step] = function() return step end
				class.target = function() return "t" .. step end
				out[#out + 1] = o.target()
				if step % 7 == 0 then for index = 1, step do class["method" .. index] = nil end end
			end
			return table.concat(out, " ")`,
		`local first, second = {}, {}
			function first.name() return "first" end
			function second.name() return "second" end
			second.padding1, second.padding2, second.padding3 = 1, 2, 3
			local meta = {__index = first}
			local o, out = setmetatable({}, meta), {}
			for step = 1, 8 do
				out[#out + 1] = o.name()
				if step % 2 == 0 then meta.__index = (meta.__index == first) and second or first end
			end
			return table.concat(out, " ")`,
		`local class = {name = "class"}
			local meta = {}
			local o, out = setmetatable({}, meta), {}
			for step = 1, 10 do
				out[#out + 1] = tostring(o.name)
				if step == 2 then meta.__index = class end
				if step == 4 then meta.__index = nil; meta.other = 1 end
				if step == 6 then meta.__index = class; meta.other = nil end
				if step == 8 then for index = 1, 50 do meta["filler" .. index] = index end end
			end
			return table.concat(out, " ")`,
		`local classes = {}
			for index = 1, 3 do
				local class = {}; class.__index = class
				for filler = 1, index * 3 do class["filler" .. filler] = filler end
				function class.who() return "class" .. index end
				classes[index] = class
			end
			local out = {}
			for step = 1, 12 do
				local o = setmetatable({}, classes[step % 3 + 1])
				if step % 4 == 0 then o.who = function() return "own" end end
				out[#out + 1] = o.who()
			end
			return table.concat(out, " ")`,
		`local class = {10, 20, 30}
			local o, out = setmetatable({}, {__index = class}), {}
			for step = 1, 6 do
				out[#out + 1] = tostring(o[2]) .. ":" .. tostring(o.missing)
				if step == 2 then class[2] = nil end
				if step == 4 then class.missing = "found"; class[2] = "back" end
			end
			return table.concat(out, " ")`,
		`local base = {inherited = "base"}
			local middle = setmetatable({}, {__index = base})
			local o, out = setmetatable({}, {__index = middle}), {}
			for step = 1, 8 do
				out[#out + 1] = tostring(o.inherited)
				if step == 2 then middle.inherited = "middle" end
				if step == 4 then middle.inherited = nil end
				if step == 6 then base.inherited = nil end
			end
			return table.concat(out, " ")`,
		`local class = {}; class.__index = class
			function class:get() return self.value end
			local out = {}
			for step = 1, 6 do
				local o = setmetatable({value = step}, class)
				if step == 3 then class.get = function(self) return -self.value end end
				if step == 5 then setmetatable(o, nil) end
				out[#out + 1] = tostring(o.get and o:get())
			end
			return table.concat(out, " ")`,
		`local meta = {}
			meta.__index = meta
			meta.value = "from the metatable"
			local o, out = setmetatable({}, meta), {}
			for step = 1, 6 do
				out[#out + 1] = tostring(o.value) .. "/" .. tostring(rawget(o, "value"))
				if step == 2 then meta.value = nil end
				if step == 4 then meta.__index = function() return "function" end end
			end
			return table.concat(out, " ")`,
		`local class = {}; class.__index = class
			function class.method() return "method" end
			local o, out = setmetatable({}, class), {}
			for step = 1, 6 do
				out[#out + 1] = o.method()
				collectgarbage()
				if step == 3 then class = nil; setmetatable(o, {__index = {method = function() return "replaced" end}}) end
			end
			return table.concat(out, " ")`,
		`local out = {}
			for round = 1, 24 do
				local meta = {__index = {name = "right"}}
				local o = setmetatable({}, meta)
				for step = 1, 3 do
					out[#out + 1] = o.name
					if step == 1 then
						for index = 1, 40 + round do meta["filler" .. index] = {name = "wrong"} end
					end
				end
			end
			return (table.concat(out, " "):gsub("right", "r"))`,
	}
}
