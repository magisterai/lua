package lua

func init() {
	// each operator is applied by one instruction to operands of every numeric shape, so the rule
	// the interpreter applies in place and the complete rule it falls back to are both compared.
	operands := `local operands = {0, 1, -1, 2, -2, 3, -3, 7, -7, 63, 64, 65, -64, 1000, math.maxinteger, math.mininteger,
		2^53, 2^53 + 1, -(2^53), 9007199254740993, -9007199254740993, 2^63, -(2^63), 0.0, -0.0, 0.5, -0.5, 1.5, 2.5,
		1e308, -1e308, 1/0, -1/0, 0/0, "10", "0x10", "1e1", "x", true}
		local function show(ok, value)
			if not ok then return "error" end
			if value ~= value then return "nan" end
			return math.type(value) and (math.type(value):sub(1, 1) .. ":" .. string.format("%.17g", value)) or tostring(value)
		end `
	binary := func(operator string) string {
		return operands + `local out = {}
			for _, a in ipairs(operands) do for _, b in ipairs(operands) do
				out[#out + 1] = show(pcall(function() return a ` + operator + ` b end))
			end end
			return table.concat(out, " ")`
	}
	sources := []string{}
	operators := []string{"+", "-", "*", "/", "//", "%", "&", "|", "~", "<<", ">>", "<", "<=", ">", ">=", "=="}
	for _, operator := range operators {
		sources = append(sources, binary(operator))
	}
	conformanceSources["operators in place"] = append(sources,
		`local out = {}
			for shift = -70, 70, 7 do out[#out + 1] = (1 << shift) .. "," .. (-1 >> shift) .. "," .. (5 << shift) end
			return table.concat(out, " ")`,
		`local out = {}
			for divisor = -4, 4 do if divisor ~= 0 then for dividend = -9, 9, 3 do
				out[#out + 1] = (dividend // divisor) .. "," .. (dividend % divisor)
			end end end
			return table.concat(out, " ")`,
		`return pcall(function() local zero = 0; return 1 // zero end)`,
		`return pcall(function() local zero = 0; return 1 % zero end)`,
		`local zero = 0
			return 1 / zero, -1 / zero, 1 // 0.0, 1 % 0.0 ~= 1 % 0.0, math.mininteger // -1, math.mininteger % -1`,
		`local count, x = 0, 0.5
			for index = -3, 3 do
				if x < index then count = count + 1 end; if index < x then count = count + 10 end
				if x <= index then count = count + 100 end; if index >= x then count = count + 1000 end
			end
			return count`,
		`local big, out = 2^53, {}
			for _, integer in ipairs{9007199254740991, 9007199254740992, 9007199254740993, math.maxinteger} do
				out[#out + 1] = tostring(integer < big) .. tostring(integer <= big) .. tostring(big < integer) ..
					tostring(big <= integer) .. tostring(integer == big)
			end
			return table.concat(out, " ")`,
		`local nan, out = 0/0, {}
			for _, other in ipairs{1, 1.5, nan} do
				out[#out + 1] = tostring(nan < other) .. tostring(nan <= other) .. tostring(other < nan) ..
					tostring(other >= nan)
			end
			return table.concat(out, " ")`,
		`local total = 0; for index = 1, 100 do total = total + index * 0.5 - index / 4 + index // 3 + index % 7 end
			return total, math.type(total)`,
		`local total = 0
			for index = 1, 100 do total = total + ((index & 0xff) ~ (index >> 3) | (index << 2)) end
			return total`,
		`return math.maxinteger + 1.0, math.maxinteger * 2.0, math.mininteger - 1.0, 9007199254740993 + 0.0,
			(2^53 + 1) - 9007199254740993, 3 / 2, 4 / 2, math.type(4 / 2), 7 // 2.0, 7 % 2.5, -7 % 2.5`,
	)
}
