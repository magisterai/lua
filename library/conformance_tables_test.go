package library

func init() {
	message := func(body string) string {
		return "local ok, message = pcall(function() " + body + " end); return message"
	}
	list := `local function list(t, last) local out = ""
			for index = 1, last or #t do out = out .. tostring(t[index]) .. "," end; return out end
		`
	conformanceSources["tables"] = []string{
		// string escapes beyond unicode, which lua encodes in up to six bytes
		`return "\u{0}\u{7F}" == "\x00\x7F", "\u{80}\u{7FF}" == "\xC2\x80\xDF\xBF", ("\u{D800}"):byte(1, -1)`,
		`return ("\u{10000}\u{1FFFFF}"):byte(1, -1)`, `return ("\u{200000}\u{3FFFFFF}"):byte(1, -1)`,
		`return ("\u{4000000}\u{7FFFFFFF}"):byte(1, -1)`, `return (load('return "\\u{80000000}"'))`,
		`return #"\u{7FFFFFFF}", #"\u{FFFF}", "\u{48}\u{49}"`,
		// concat
		`return table.concat({1, 2, 3}), table.concat({1, 2, 3}, ","), table.concat({1, 2, 3}, ",", 2)`,
		`return table.concat({1, 2, 3}, ",", 2, 3), table.concat({}, ","), table.concat({"a", 1.5, 2}, "-")`,
		`return table.concat({1, 2, 3}, ",", 3, 2), table.concat({1, 2, 3}, ", ", 1, 1), table.concat({"x"}, "sep")`,
		`return table.concat({[0] = "z", "a"}, ",", 0, 1),
			table.concat({1, 2, 3}, 0), table.concat({1, 2}, ",", "1", "2")`,
		`return table.concat({"a", "b"}, ("-"):rep(3)),
			#table.concat({("x"):rep(100), ("y"):rep(100)}, ("z"):rep(100))`,
		`local big = {}; for index = 1, 500 do big[index] = index end;
			return #table.concat(big), #table.concat(big, ", ")`,
		// insert and remove
		list + `local t = {1, 2, 3}; table.insert(t, 4); table.insert(t, 1, 0);
			table.insert(t, 3, 99); return list(t), #t`,
		list + `local t = {}; table.insert(t, "a"); table.insert(t, 1, "b"); table.insert(t, 3, "c"); return list(t)`,
		list + `local t = {1, 2, 3, 4, 5}; local a, b, c = table.remove(t), table.remove(t, 1), table.remove(t, 2)
			return a, b, c, list(t), #t`,
		`return table.remove({}), table.remove({}, 0),
			table.remove({1}, 1), table.remove({1, 2}, 3), #{table.remove({})}`,
		`local t = {1, 2, 3}; return table.remove(t, #t + 1), #t, table.remove(t, 3), #t, select("#", table.remove(t))`,
		list + `local t = {}; for index = 1, 20 do table.insert(t, 1, index) end; for _ = 1, 5 do table.remove(t, 1) end
			return list(t)`,
		list + `local t = {n = 0}; table.insert(t, "x"); t.n = 5; return list(t), t.n, #t`,
		// pack and unpack
		`local p = table.pack(1, nil, 3);
			return p.n, p[1], p[2], p[3], table.pack().n, #table.pack(1, 2), next(table.pack()) `,
		`return table.unpack({1, 2, 3})`, `return table.unpack({1, 2, 3}, 2)`, `return table.unpack({1, 2, 3}, 2, 5)`,
		`return table.unpack({}, 1, 0)`, `return select("#", table.unpack({}, 1, 3)), select("#", table.unpack({}))`,
		`return table.unpack({1, 2, 3}, -1, 1)`, `return table.unpack({1, 2}, "1", "2")`,
		`return table.unpack({1, 2, 3}, 3, 3)`, `return table.unpack({n = 3, 1, 2}, 1, 3)`,
		`local t = {}; for i = 1, 300 do t[i] = i end; return select("#", table.unpack(t))`,
		`local function sum(...) local total = 0; for _, v in ipairs({...}) do total = total + v end; return total end
			local t = {}; for i = 1, 1000 do t[i] = i end; return sum(table.unpack(t)), select(1000, table.unpack(t))`,
		`return table.unpack(table.pack(table.unpack({"a", "b", "c"})))`,
		`local t = {}; for i = 1, 100000 do t[i] = i end
			return select("#", table.unpack(t)), (select(100000, table.unpack(t))), #{table.unpack(t)}`,
		`return select("#", table.unpack({}, 1, 200000)), select("#", table.unpack({}, -99999, 100000))`,
		`local function count(...) return select("#", ...) end
			local t = table.create(70000); for i = 1, 70000 do t[i] = true end; return count(table.unpack(t))`,
		`local t = table.create(0, 100); for i = 1, 100 do t["k" .. i] = i end
			local n = 0; for _ in pairs(t) do n = n + 1 end; return n, #t, t.k1, t.k100`,
		`local t = table.create(3, 3); t.a, t.b, t[1], t[2] = 1, 2, 3, 4; t.a = nil
			return t.b, #t, next(table.create(0, 1000)), rawlen(table.create(5, 5))`,
		// move
		list + `return list(table.move({1, 2, 3, 4, 5}, 2, 4, 1)),
			list(table.move({1, 2, 3}, 1, 3, 3)), list(table.move({1, 2, 3}, 1, 3, 1, {}))`,
		list + `return list(table.move({1, 2, 3}, 2, 1, 1)),
			list(table.move({1, 2, 3}, 1, 3, 2)), list(table.move({1, 2, 3}, 1, 2, 5), 6)`,
		list + `local a, b = {1, 2, 3}, {9, 9, 9, 9};
			local r = table.move(a, 1, 3, 2, b); return r == b, list(b), list(a)`,
		list + `local t = {1, 2, 3, 4, 5}; table.move(t, 1, 5, 0); return list(t), t[0]`,
		// sort
		list + `local t = {5, 2, 8, 1, 9, 3}; table.sort(t); return list(t)`,
		list + `local t = {5, 2, 8, 1, 9, 3}; table.sort(t, function(a, b) return a > b end); return list(t)`,
		list + `local t = {"b", "a", "c", "B", "A"}; table.sort(t); return list(t)`,
		list + `local t = {3, 1, 2}; table.sort(t); local u = {2, 1}; table.sort(u);
			local v = {1}; table.sort(v); return list(t), list(u), list(v)`,
		list + `local t = {1.5, 1, 2.5, 2, -1, 0.5}; table.sort(t); return list(t)`,
		list + `local t = {}; for i = 1, 100 do t[i] = (i * 37) % 101 end; table.sort(t); return list(t)`,
		list + `local t = {}; for i = 1, 300 do t[i] = (i * 7919) % 1009 end;
			table.sort(t, function(a, b) return a > b end)
			local ok = true; for i = 2, 300 do ok = ok and t[i - 1] >= t[i] end; return ok, t[1], t[300], t[150]`,
		list + `local t = {}; for i = 1, 60 do t[i] = {key = i % 5, id = i} end
			table.sort(t, function(a, b) return a.key < b.key end)
			local out = ""; for i = 1, 60 do out = out .. t[i].id .. "," end; return out`,
		list + `local t = {}; for i = 1, 40 do t[i] = {key = (i * 3) % 4, id = i} end
			table.sort(t, function(a, b) return a.key > b.key end)
			local out = ""; for i = 1, 40 do out = out .. t[i].id .. "," end; return out`,
		list + `local t = {3, 3, 3, 1, 1, 2, 2}; table.sort(t); return list(t)`,
		list + `local t = {}; table.sort(t); return #t`,
		list + `local calls = 0; local t = {4, 3, 2, 1, 5, 6, 7}
			table.sort(t, function(a, b) calls = calls + 1; return a < b end); return list(t), calls`,
		list + `local t = {5, 4, 3, 2, 1, 6, 7, 8, 9, 10, 15, 14, 13, 12, 11}; local calls = 0
			table.sort(t, function(a, b) calls = calls + 1; return a < b end); return list(t), calls`,
		list + `local lt = {__lt = function(a, b) return a.v < b.v end}
			local t = {}; for i = 1, 10 do t[i] = setmetatable({v = (i * 7) % 10}, lt) end
			table.sort(t); local out = ""; for i = 1, 10 do out = out .. t[i].v end; return out`,
		`return pcall(table.sort, {3, 2, 1}, function(a, b) return true end)`,
		`local t = {}; for i = 1, 50 do t[i] = i end; return (pcall(table.sort, t, function(a, b) return true end))`,
		// create
		`return #table.create(10), next(table.create(10, 5)), type(table.create(0)), #table.create(3, 3)`,
		list + `local t = table.create(4); t[1], t[2] = "a", "b"; table.insert(t, "c"); return list(t), #t`,
		// metamethods
		`local function tens(_, i) if i <= 3 then return i * 10 end end
			local proxy = setmetatable({}, {__index = tens, __len = function() return 3 end})
			return table.concat(proxy, ","), table.unpack(proxy)`,
		`local log = ""; local store = {}
			local function record(_, k, v) log = log .. k .. "=" .. tostring(v) .. " "; store[k] = v end
			local proxy = setmetatable({}, {__index = store, __newindex = record, __len = function() return #store end})
			table.insert(proxy, "a"); table.insert(proxy, "b"); table.insert(proxy, 1, "c")
			local removed = table.remove(proxy, 1)
			return log, removed, #proxy`,
		`local doubled = setmetatable({}, {__newindex = function(t, k, v) rawset(t, k, v * 2) end});
			table.insert(doubled, 5)
			return doubled[1], #doubled`,
		`local store = {5, 3, 9, 1}
			local proxy = setmetatable({}, {__index = store, __newindex = store, __len = function() return #store end})
			table.sort(proxy); return table.concat(store, ","), table.concat(proxy, ",")`,
		`local t = setmetatable({1, 2, 3}, {__len = function() return 2 end});
			return table.concat(t, ","), select("#", table.unpack(t)), #t`,
		`local t = setmetatable({}, {__index = function(_, i) return i end});
			return table.concat(t, ",", 1, 5), table.unpack(t, 1, 3)`,
		`local source = setmetatable({}, {__index = function(_, i) return "v" .. i end})
			local target = setmetatable({}, {__newindex = function(t, k, v) rawset(t, k, v:upper()) end})
			table.move(source, 1, 3, 1, target); return target[1], target[2], target[3]`,
		`return table.concat("abc"), pcall(table.unpack, "abc")`,
		// errors
		message(`table.concat({1, {}, 3})`), message(`table.concat({1, 2}, ",", 1, 3)`), message(`table.concat()`),
		message(`table.concat(5)`), message(`table.concat({}, {})`), message(`table.concat({}, ",", {})`),
		message(`table.concat({}, ",", 1, {})`),
		message(`table.concat({true})`), message(`table.concat({1, 2, nil, 4}, ",", 1, 4)`),
		message(`table.concat({function() end})`), message(`table.concat({}, ",", 1.5)`),
		message(`table.insert({1, 2, 3}, 10, 5)`),
		message(`table.insert({1, 2, 3}, 0, 5)`), message(`table.insert({1, 2, 3})`),
		message(`table.insert({1, 2, 3}, 1, 2, 3)`), message(`table.insert(5, 1)`), message(`table.insert()`),
		message(`table.insert({}, "x", 1)`), message(`table.insert({}, 1.5, 1)`), message(`table.insert({}, -1, 1)`),
		message(`table.remove({1, 2, 3}, 7)`), message(`table.remove({1, 2, 3}, -1)`),
		message(`table.remove()`), message(`table.remove(5)`),
		message(`table.remove({}, 2)`), message(`table.remove({1, 2, 3}, 5)`), message(`table.remove({}, {})`),
		message(`table.unpack()`), message(`table.unpack({}, 1, 1e8)`),
		message(`table.unpack({}, {})`), message(`table.unpack(5)`),
		message(`table.unpack({}, math.mininteger, math.maxinteger)`),
		message(`table.move({}, 1, math.maxinteger, 2)`),
		message(`table.move({}, 0, math.maxinteger, 1)`), message(`table.move()`),
		message(`table.move({}, 1)`), message(`table.move({}, 1, 2)`), message(`table.move({}, 1, 2, 3, 5)`),
		message(`table.move(5, 1, 2, 3)`), message(`table.move({}, 1, 2, math.maxinteger)`),
		message(`table.sort({1, "a", 2})`), message(`table.sort({1, 2}, 5)`),
		message(`table.sort()`), message(`table.sort(5)`),
		message(`table.sort({{}, {}})`), message(`table.sort({3, 2, 1}, function() error("in comparison", 0) end)`),
		message(`local t = {}; for i = 1, 50 do t[i] = i end; table.sort(t, function(a, b) return true end)`),
		message(`table.sort(setmetatable({}, {__len = function() return math.maxinteger end}))`),
		message(`table.create(0, (1 << 31) - 2)`), message(`table.create()`), message(`table.create(-1)`),
		message(`table.create(1, -1)`), message(`table.create(2^40)`),
		message(`table.create({})`), message(`table.create(1, 2^40)`), message(`table.create(1.5)`),
		message(`table.insert(setmetatable({}, {__len = function() return "x" end}), 1)`),
		message(`table.insert(setmetatable({}, {__len = function() return 1.5 end}), 1)`),
		message(`table.concat(setmetatable({}, {__len = function() return 2 end}))`),
		message(`table.insert("abc", 1)`), message(`table.sort("abc")`),
		message(`table.unpack(nil)`), message(`table.pack():x()`),
		message(`local insert = table.insert; insert(5, 1)`), message(`local t = {f = table.concat}; t:f({})`),
		`return pcall(table.concat)`, `return pcall(table.insert, {}, 5, 1)`, `return pcall(table.unpack, {}, 1, 1e8)`,
		`return pcall(table.sort, {1, "x"})`, `return pcall(table.remove, {}, 3)`,
		// appends, with spare storage in the array part, while the next index is or was hashed.
		`local function dump(t)
				local keys = {}
				for key, value in pairs(t) do keys[#keys + 1] = tostring(key) .. "=" .. tostring(value) end
				table.sort(keys); return table.concat(keys, " ") .. " #" .. #t
			end
			local out = {}
			local t = {}; for index = 1, 5 do t[#t + 1] = index end
			t.x = 1; t[6] = "a"; out[1] = dump(t); t[6] = "b"; out[2] = dump(t); t[6] = nil; out[3] = dump(t)
			t[#t + 1] = "c"; t[#t + 1] = "d"; out[4] = dump(t); t.x = nil; t[#t + 1] = "e"; out[5] = dump(t)
			t[#t + 1] = nil; out[6] = dump(t); t[#t] = nil; t[#t + 1] = "f"; out[7] = dump(t)
			return table.concat(out, " | ")`,
		`local t, out = {}, {}
			for index = 1, 40 do
				t[#t + 1] = index
				if index % 7 == 0 then t[#t] = nil; t[#t] = nil end
				out[#out + 1] = #t
			end
			local sum = 0; for _, value in pairs(t) do sum = sum + (tonumber(value) or 1000) end
			return table.concat(out, " "), sum`,
		`local t = table.create(64); local out = {}
			for index = 1, 70 do t[#t + 1] = index end; out[1] = #t
			for index = 70, 60, -1 do t[index] = nil end; out[2] = #t
			t[#t + 1] = "x"; out[3] = #t .. t[#t]; t[1] = nil; out[4] = #t >= 59
			local empty = {}; out[5] = #empty; empty[1] = nil; out[6] = #empty; empty[#empty + 1] = 1; out[7] = #empty
			return table.concat(out, " ", 1, 3), out[4], out[5], out[6], out[7]`,
	}
}
