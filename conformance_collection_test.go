package lua

func init() {
	// the standalone reference starts in generational mode and a state here in incremental, so
	// a chunk that depends on the mode sets it first.
	incremental := func(body string) string { return `collectgarbage("incremental"); ` + body }
	conformanceSources["collectgarbage"] = []string{
		incremental(`local names, values = {"pause", "stepmul", "stepsize", "minormul", "majorminor", "minormajor"}, {}
			for index, name in ipairs(names) do values[index] = name .. "=" .. collectgarbage("param", name) end
			return table.concat(values, " ")`),
		`local values, out = {0, 1, 2, 3, 7, 10, 15, 16, 17, 31, 32, 33, 63, 64, 65, 90, 100, 127, 128, 129, 200, 250,
				255, 256, 257, 500, 511, 512, 1000, 1023, 1024, 1025, 5000, 8192, 9600, 12800, 30000, 65535, 65536,
				100000, 396799, 396800, 396801, 1000000, 0x7ffffffe, 0x7fffffff}, {}
			for _, value in ipairs(values) do
				collectgarbage("param", "minormul", value); out[#out + 1] = collectgarbage("param", "minormul")
			end
			return table.concat(out, " ")`,
		`local out = {}
			for _, name in ipairs{"pause", "stepmul", "stepsize", "minormul", "majorminor", "minormajor"} do
				local before = collectgarbage("param", name)
				out[#out + 1] = tostring(collectgarbage("param", name, 77) == before)
				out[#out + 1] = collectgarbage("param", name, before)
				out[#out + 1] = tostring(collectgarbage("param", name) == before)
			end
			return table.concat(out, " ")`,
		`return pcall(collectgarbage, "param")`, `return pcall(collectgarbage, "param", "bogus")`,
		`return pcall(collectgarbage, "param", "pause", "x")`, `return pcall(collectgarbage, "param", "pause", 1.5)`,
		`return pcall(collectgarbage, "param", {})`, `return pcall(collectgarbage, "param", 1)`,
		`collectgarbage("param", "minormul", 30)
			return collectgarbage("param", "minormul", -5), collectgarbage("param", "minormul", 2^31),
				collectgarbage("param", "minormul", 2^40 + 7), collectgarbage("param", "minormul", "12"),
				collectgarbage("param", "minormul", nil), collectgarbage("param", "minormul", 3.0),
				collectgarbage("param", "minormul", math.mininteger), collectgarbage("param", "minormul")`,
		`return pcall(collectgarbage, "bogus")`, `return pcall(collectgarbage, 1)`, `return pcall(collectgarbage, {})`,
		`return pcall(collectgarbage, "step", "x")`, `return pcall(collectgarbage, "step", 1.5)`,
		`return pcall(collectgarbage, nil)`, `return pcall(collectgarbage, "collect", "extra", 1)`,
		`return collectgarbage("stop"), collectgarbage("isrunning"), collectgarbage("restart"),
			collectgarbage("isrunning"), collectgarbage("collect"), collectgarbage(), math.type(collectgarbage("count"))`,
		incremental(`return collectgarbage("generational"), collectgarbage("generational"),
			collectgarbage("incremental"), collectgarbage("incremental")`),
		`collectgarbage("generational")
			return collectgarbage("step"), collectgarbage("step", 0), collectgarbage("step", 1),
				collectgarbage("step", 100000000), collectgarbage("generational")`,
		`collectgarbage("generational")
			local weak = setmetatable({}, {__mode = "v"}); weak[1] = {}
			local finalized = false
			setmetatable({}, {__gc = function() finalized = true end})
			collectgarbage("step"); collectgarbage("step")
			return weak[1], finalized`,
		incremental(`collectgarbage(); return collectgarbage("step", 1), collectgarbage("step", 2)`),
		incremental(`collectgarbage("stop"); collectgarbage()
			local steps = 0; repeat steps = steps + 1 until collectgarbage("step", 0)
			return steps > 1, collectgarbage("isrunning")`),
		incremental(`collectgarbage("stop"); collectgarbage()
			local weak = setmetatable({}, {__mode = "v"}); weak[1] = {}
			repeat until collectgarbage("step", 0)
			return weak[1], collectgarbage("isrunning")`),
		incremental(`collectgarbage("param", "stepsize", 0)
			return collectgarbage("step"), collectgarbage("step"), collectgarbage("step", 1),
				collectgarbage("isrunning"), collectgarbage("param", "stepsize")`),
		incremental(`collectgarbage("param", "stepmul", 0)
			return collectgarbage("step"), collectgarbage("step"), collectgarbage("param", "stepmul")`),
		incremental(`collectgarbage("param", "stepsize", 0)
			local weak = setmetatable({}, {__mode = "v"}); (function() weak[1] = {} end)()
			collectgarbage("step"); collectgarbage("step"); return weak[1], next(weak)`),
		incremental(`collectgarbage("stop"); collectgarbage()
			local function steps(size) collectgarbage(); local count = 0
				repeat count = count + 1 until collectgarbage("step", size); return count end
			return steps(64) < steps(8), steps(1 << 40) < 20, steps(math.maxinteger) < 20`),
		`local seen
			setmetatable({}, {__gc = function()
				seen = table.pack(collectgarbage("count"), collectgarbage("step"), collectgarbage(),
					collectgarbage("isrunning"), collectgarbage("param", "pause"), collectgarbage("incremental"),
					collectgarbage("stop"), collectgarbage("restart"), collectgarbage("generational"),
					collectgarbage("param", "pause", 10), pcall(collectgarbage, "bogus"))
			end})
			collectgarbage()
			local out = {}; for index = 1, seen.n do out[index] = tostring(seen[index]) end
			return table.concat(out, " "), collectgarbage("param", "pause")`,
		incremental(`local t = {0, 2, 10, 90, 500, 5000, 30000, 0x7ffffffe}
			for i = 1, #t do
				collectgarbage("param", "pause", t[i])
				for j = 1, #t do
					collectgarbage("param", "stepmul", t[j]); collectgarbage("step", t[j])
					local garbage = {}; for index = 1, 50 do garbage[index] = {index} end
				end
			end
			return collectgarbage("param", "pause"), collectgarbage("param", "stepmul")`),
		incremental(`collectgarbage("param", "pause", 0); collectgarbage("param", "stepsize", 1)
			local weak, kept = setmetatable({}, {__mode = "k"}), {}
			for index = 1, 2000 do local key = {}; weak[key] = index; if index % 100 == 0 then kept[#kept + 1] = key end end
			collectgarbage(); local count = 0; for _ in pairs(weak) do count = count + 1 end
			return count, #kept`),
	}
}
