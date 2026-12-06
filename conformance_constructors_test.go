package lua

func init() {
	const build = `local function build(count, tail)
				local block, whole = "", "return {"
				for index = 1, count % 100 do whole = whole .. index .. "," end
				for index = 1, 100 do block = block .. index .. "," end
				for round = 1, count // 100 do whole = whole .. block end
				return load(whole .. (tail or "") .. "}")
			end
			`
	conformanceSources["table constructors"] = []string{
		// the items of a list are stored fifty at a time: every length about a multiple of that.
		build + `local sizes = ""
			for _, count in ipairs({0, 1, 2, 49, 50, 51, 99, 100, 101, 149, 150, 151, 255, 256, 257, 300}) do
				local t = build(count)()
				sizes = sizes .. #t .. ":" .. tostring(t[count]) .. ":" .. tostring(t[count + 1]) .. " "
			end
			return sizes`,
		build + `local sizes = ""
			for _, count in ipairs({0, 1, 49, 50, 51, 100, 101, 254, 255, 256, 300, 1000}) do
				local t = build(count, "...")("a", "b", "c")
				sizes = sizes .. #t .. ":" .. tostring(t[count]) .. ":" .. t[count + 1] .. t[count + 3] .. " "
			end
			return sizes`,
		build + `local t = build(70000)()
			local u = build(70000, "select(2, ...)")("a", "b", "c")
			return #t, t[1], t[65536], t[65537], t[70000], t[70001], #u, u[70000], u[70001], u[70002], u[70003]`,
		`local order = ""
			local function note(value) order = order .. tostring(value) .. " " return value end
			local t = {note(1), a = note("a"), note(2), [note("k")] = note("v"), note(3), note(4), n = note(nil)}
			return order, t[1], t[2], t[3], t[4], t.a, t.k, t.n, #t`,
		`local function none() end
			local function two() return "x", "y" end
			return #{none()}, #{two()}, #{two(), two()}, #{(two())}, #{two(), none()}, #{none(), two()},
				#{nil, nil, 3}, #{n = 1, two()}, #{two(), n = 1}, select("#", table.unpack({two(), n = two()}))`,
		// a constructor with holes: which border the length finds depends on the room the table
		// was made with and on where the search begins.
		`local function f() return nil end
			local t = {1, 2, 3, nil, 5, nil, nil, 8}
			local grown = {1, nil, 3}
			grown[4] = 4
			local cut = {1, 2, 3, 4, 5, 6, 7, 8}
			cut[8], cut[7], cut[3] = nil, nil, nil
			return #{1, nil, 3}, #{nil, 2}, #{1, 2, nil, 4, nil}, #{n = 1, nil, 2}, #t, #{nil}, #{nil, nil},
				#{1, nil}, #{f(), 2, f()}, #{1, f(), 3, f(), 5}, #grown, #cut, #{nil, nil, nil, nil, nil, 6},
				#{1, 2, 3, 4, 5, 6, nil, nil, nil, 10}`,
		`local t = {nil, nil, 3}
			local before = #t
			t[1] = 1
			local one = #t
			t[2] = 2
			local full = #t
			t[3] = nil
			local two = #t
			t[2], t[1] = nil, nil
			return before, one, full, two, #t`,
		`local t = {1, 2}
			t = {t[2], t[1], t, #t}
			local nested = {{1, {2, {3, 4}}}, {{}}, x = {y = {5}}}
			return t[1], t[2], t[3] ~= t, t[4], nested[1][2][2][2], #nested, #nested[2][1], nested.x.y[1]`,
		`local function list(...) return {..., "end"}, {"start", ...}, {...} end
			local a, b, c = list(1, 2, 3)
			return #a, a[1], a[2], #b, b[4], #c, c[3], #{list()}`,
		`local seen = {pcall(function() return {1, 2, error("in an item", 0), 4} end)}
			local named = select(2, pcall(function() local missing return {1, missing.field, 3} end))
			local arithmetic = select(2, pcall(function() return {1, 2, {} + 1} end))
			return seen[1], seen[2], named, arithmetic`,
		// items that wait in registers outlive a yield and a collection.
		`local co = coroutine.wrap(function() return {1, coroutine.yield("first"), {}, coroutine.yield("second"), 5} end)
			local first, second = co(), co("a")
			local t = co("b")
			return first, second, t[1], t[2], type(t[3]), t[4], t[5], #t`,
		`local t = {{}, {"kept"}, collectgarbage() and {}, {{}}, (collectgarbage("step") or true) and "s", {}}
			return #t, type(t[1]), t[2][1], type(t[3]), type(t[4][1]), t[5], type(t[6])`,
		// fields with keys beside list items, and more of either than the table is made with room for.
		`local record = {name = "n", 1, value = 2, 2, [3] = "three", 3, [10] = "ten", last = true, 4}
			local count, sum = 0, 0
			for key, value in pairs(record) do count = count + 1 if type(value) == "number" then sum = sum + value end end
			return #record, record[3], record[4], record[10], record.name, record.value, record.last, count, sum`,
		build + `local many = "return {"
			for index = 1, 200 do many = many .. "k" .. index .. " = " .. index .. ", " end
			local record = load(many .. "1, 2, 3}")()
			local count, sum = 0, 0
			for key, value in pairs(record) do count, sum = count + 1, sum + value end
			local long = build(300, "x = 1, y = 2")()
			return count, sum, #record, record.k1, record.k200, #long, long.x, long.y, long[300]`,
		// what a constructor has stored is not left in a register to be kept alive.
		`local weak = setmetatable({{}, {}, {}}, {__mode = "v"})
			local kept = {weak[2]}
			collectgarbage()
			return weak[1], type(weak[2]), weak[3], #kept`,
		`local function lines(f)
				local seen = ""
				debug.sethook(function(_, line) seen = seen .. line .. " " end, "l")
				f()
				debug.sethook()
				return seen
			end
			local function g() return 7, 8 end
			return lines(function()
				local t = {
					1,
					2,
					3
				}
			end), lines(function()
				local t = {
					1, 2,
					x = 3,
					4,
					g()
				}
				return t
			end), lines(function()
				local t = { g(),
					g(),
					y = g(),
					[g()] = g(),
					g(), }
			end), lines(function()
				local t =
				{
					{
						1,
						2 },
					{} ,
					"s"
					,
				}
			end)`,
	}
}
