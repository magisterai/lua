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
}
