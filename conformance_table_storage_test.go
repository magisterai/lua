package lua

// a table is made of storage another table left, and a field with a constant key is stored with
// one walk of the hash part. every case here makes tables, drops them and makes more, or stores a
// key the table does not hold yet, and counts what each table holds afterwards.
func init() {
	conformanceSources["table storage"] = []string{
		`local function count(t) local n, sum = 0, 0; for _, v in pairs(t) do n = n + 1; sum = sum + v end; return n, sum end
			local total = 0
			for round = 1, 3000 do
				local a, b, c = {x = round}, {x = round, y = 2}, {p = 1, q = 2, r = 3, s = round}
				local d, e = {round, 2, 3}, {round, x = 1, y = 2, 4}
				local n1, s1 = count(a); local n2, s2 = count(b); local n3, s3 = count(c)
				local n4, s4 = count(d); local n5, s5 = count(e)
				total = total + n1 + n2 + n3 + n4 + n5 + (s1 + s2 + s3 + s4 + s5) % 7
			end
			return total`,
		`local function keys(t) local n = 0; for _ in pairs(t) do n = n + 1 end; return n end
			local seen = 0
			for round = 1, 2000 do
				local wide = {a = 1, b = 2, c = 3, d = 4, e = 5, f = 6, g = 7, h = 8}
				wide = nil
				local narrow = {z = round}
				seen = seen + keys(narrow) + (narrow.a == nil and 0 or 1000) + (narrow.h == nil and 0 or 1000)
				local list = {round}
				seen = seen + #list + (list[2] == nil and 0 or 1000)
			end
			return seen`,
		`local t = {x = 1}
			t.y = 2; t.z = 3; t.w = 4; t.v = 5; t.u = 6; t.s = 7; t.r = 8; t.q = 9
			local n, sum = 0, 0; for _, v in pairs(t) do n = n + 1; sum = sum + v end
			return n, sum, t.x, t.q, t.missing`,
		`local t = {}
			t.a = 1; t.b = 2; t.a = nil; t.c = 3; t.a = 4; t.b = nil; t.b = nil; t.d = 5; t.b = 6
			local n, sum = 0, 0; for _, v in pairs(t) do n = n + 1; sum = sum + v end
			return n, sum, t.a, t.b, t.c, t.d`,
		`local log = {}
			local t = setmetatable({held = 1}, {__newindex = function(self, key, value)
				log[#log + 1] = key; rawset(self, key, value) end})
			t.held = 2; t.fresh = 3; t.fresh = 4; t.held = nil; t.held = 5; t.other = 6
			return t.held, t.fresh, t.other, table.concat(log, ",")`,
		`local t = setmetatable({a = 1}, {__newindex = function() end})
			t.b = 2; t.a = 3; t.c = 4
			return t.a, t.b, t.c, rawget(t, "b")`,
		`local t = {x = 1}
			t[1] = "one"; t[2] = "two"; t[1.5] = "half"; t[true] = "yes"; t[2 ^ 53] = "big"; t[-1] = "minus"
			t[3.0] = "three"
			local n = 0; for _ in pairs(t) do n = n + 1 end
			return n, #t, t[1], t[2], t[3], t[1.5], t[true], t[2 ^ 53], t[-1], t.x`,
		`local ok, message = pcall(function() local t = {x = 1}; t[0 / 0] = 1 end)
			local ok2, message2 = pcall(function() local t = {x = 1}; local k; t[k] = 1 end)
			return ok, message, ok2, message2`,
		`local total = 0
			for length = 0, 70 do
				local list = {}
				for index = 1, length do list[#list + 1] = index * 2 end
				local sum = 0; for index = 1, #list do sum = sum + list[index] end
				total = total + #list + sum + (list[length + 1] == nil and 0 or 100000)
			end
			return total`,
		`local total = 0
			for round = 1, 400 do
				local object = {}
				object.name = round; object.kind = "k"; object[1] = round; object[2] = round + 1
				object.next = {round}
				local n = 0; for _ in pairs(object) do n = n + 1 end
				total = total + n + #object + #object.next + object.name
			end
			return total`,
		`local shapes = {}
			for size = 1, 40 do
				local fields = {}
				for index = 1, size do fields[index] = "k" .. index .. "=" .. index end
				shapes[size] = load("return {" .. table.concat(fields, ",") .. "}")
			end
			local total = 0
			for round = 1, 60 do
				for size = 40, 1, -3 do
					local t = shapes[size](); local n, sum = 0, 0
					for _, v in pairs(t) do n = n + 1; sum = sum + v end
					total = total + n * 1000 + sum
					if n ~= size then return "a table of " .. size .. " fields holds " .. n end
				end
				if round % 7 == 0 then collectgarbage("step") end
			end
			return total`,
		`local kept = {}
			for round = 1, 500 do
				local t = {id = round, pair = {round, -round}}
				if round % 50 == 0 then kept[#kept + 1] = t end
				if round % 100 == 0 then collectgarbage() end
			end
			local sum = 0
			for _, t in ipairs(kept) do sum = sum + t.id + t.pair[1] + t.pair[2] + #t.pair end
			return #kept, sum`,
		`local weak = setmetatable({}, {__mode = "v"})
			for round = 1, 300 do weak[round] = {value = round} end
			collectgarbage()
			local fresh = {}
			for round = 1, 300 do fresh[round] = {other = round} end
			local stale = 0
			for round = 1, 300 do if fresh[round].value ~= nil or fresh[round].other ~= round then stale = stale + 1 end end
			return stale, next(weak) == nil`,
		`local function point(x, y) return {x = x, y = y} end
			local function add(a, b) return point(a.x + b.x, a.y + b.y) end
			local sum = point(0, 0)
			for index = 1, 5000 do sum = add(sum, point(index, -index)) end
			local n = 0; for _ in pairs(sum) do n = n + 1 end
			return sum.x, sum.y, n`,
	}
}
