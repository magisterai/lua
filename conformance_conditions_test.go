package lua

func init() {
	// conditions compile to branches. every shape is tried on every pair of truth values, with
	// each operand logging that it was evaluated, so short-circuit order is compared too.
	shapes := []string{
		"A()", "not A()", "A() and B()", "A() or B()", "not A() and B()", "not (A() and B())", "A() and not B()",
		"not A() or not B()", "not (A() or B())", "(A() or B()) and C()", "A() or (B() and C())", "A() and B() or C()",
		"not ((A() and B()) or C())", "A() == B()", "not (A() == B())", "A() ~= nil and B()", "(A() and 1) or (B() and 2)",
		"a", "not a", "a and b", "a or b", "not a and not b", "a and A()", "A() and a", "a or A() and b",
		"true", "false", "nil", "1", "not nil", "true and A()", "false or A()", "nil and A()", "true or A()",
	}
	prelude := `local values = {nil, false, true, 0, "", {}}
		local log, a, b
		local function operand(name, value) return function() log[#log + 1] = name; return value end end
		local out = {} `
	var sources []string
	for _, shape := range shapes {
		sources = append(sources, prelude+`
			for first = 1, 6 do for second = 1, 6 do
				log = {}; a, b = values[first], values[second]
				local A, B, C = operand("A", a), operand("B", b), operand("C", first == second)
				local taken = "n"
				if `+shape+` then taken = "y" end
				local loops, guard = 0, 0
				while `+shape+` do loops = loops + 1; guard = guard + 1; if guard == 2 then break end end
				out[#out + 1] = taken .. loops .. table.concat(log)
			end end
			return table.concat(out, " ")`)
	}
	conformanceSources["conditions"] = append(sources,
		// a loop that waits for a value to be collected: the condition must not keep it alive.
		`local weak = setmetatable({{}}, {__mode = "v"})
			local rounds = 0
			while weak[1] do rounds = rounds + 1; local garbage = {}; collectgarbage() end
			return rounds < 3`,
		`local weak, flag = setmetatable({{}}, {__mode = "v"}), true
			local rounds = 0
			while weak[1] and flag do rounds = rounds + 1; collectgarbage() end
			return rounds < 3`,
		`local weak = setmetatable({{}}, {__mode = "v"})
			local rounds = 0
			while not not weak[1] or rounds == 0 do rounds = rounds + 1; collectgarbage() end
			return rounds < 4`,
		// the body uses no temporary register, so only the test itself can drop the reference.
		`local weak = setmetatable({{}}, {__mode = "v"})
			local rounds, garbage = 0
			while weak[1] do rounds = rounds + 1; garbage = {} end
			return rounds < 10000000`,
		`local weak, flag = setmetatable({{}}, {__mode = "v"}), true
			local rounds, garbage = 0
			while weak[1] and flag do rounds = rounds + 1; garbage = {} end
			return rounds < 10000000`,
		`local count = 0; while true do count = count + 1; if count >= 5 then break end end
			while false do count = count + 100 end; while nil do count = count + 100 end
			if true then count = count + 1 end; if false then count = count + 100 elseif 1 then count = count + 1 end
			return count`,
		`local t, n = {}, 0
			for index = 1, 10 do if not t[index] and index % 2 == 0 or index == 7 then n = n + index; t[index + 1] = true end end
			return n`,
		`local function f(x) if x and x > 2 or not x then return "yes" end return "no" end
			return f(nil), f(false), f(1), f(3), pcall(f, "s")`,
		`local x; return pcall(function() while x.field do end end)`,
		`local x = 1; return pcall(function() if not (x < {}) then return 1 end end)`,
		`local t = setmetatable({}, {__index = function(_, key) return key == "yes" end})
			local out = {}
			if t.yes then out[#out + 1] = "a" end; if not t.no then out[#out + 1] = "b" end
			if t.yes and not t.no then out[#out + 1] = "c" end; while t.no do out[#out + 1] = "d" end
			return table.concat(out)`,
	)
}
