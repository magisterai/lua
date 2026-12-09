package lua

// a coroutine is given the stack of one that ended before it. every case here runs coroutines
// one after another, or many at once and then more, and checks that each sees its own values
// and nothing of the coroutine whose stack it has.
func init() {
	conformanceSources["coroutine storage"] = []string{
		`local function wide(a) local b, c, d, e, f, g, h = a + 1, a + 2, a + 3, a + 4, a + 5, a + 6, a + 7
				return a + b + c + d + e + f + g + h end
			local function bare(...) local a, b, c, d, e, f, g, h = ...
				local count = 0
				for _, value in ipairs({a, b, c, d, e, f, g, h}) do count = count + 1 end
				return select("#", ...), count, a, h end
			local total = 0
			for round = 1, 500 do
				local done, sum = coroutine.resume(coroutine.create(wide), round)
				local done2, given, seen, first, last = coroutine.resume(coroutine.create(bare))
				local done3, given3, seen3, first3 = coroutine.resume(coroutine.create(bare), round)
				total = total + sum + given + seen + given3 + seen3 + first3
					+ (first == nil and 0 or 1e9) + (last == nil and 0 or 1e9)
			end
			return total`,
		`local function unset() local a, b, c; local t = {}; local d, e
				return a == nil and b == nil and c == nil and d == nil and e == nil and next(t) == nil end
			local function fill(n) local a, b, c, d, e, f = n, {n}, "s" .. n, n * 2, {n, n}, function() return n end
				return f() + #b + #e + #c end
			local clean, sum = 0, 0
			for round = 1, 400 do
				sum = sum + coroutine.wrap(fill)(round)
				if coroutine.wrap(unset)() then clean = clean + 1 end
			end
			return clean, sum`,
		`local threads = {}
			for index = 1, 300 do
				threads[index] = coroutine.create(function(first)
					local held = {first}
					while true do held[#held + 1] = coroutine.yield(#held) end
				end)
				coroutine.resume(threads[index], index)
			end
			for index = 1, 300, 2 do threads[index] = nil end
			collectgarbage()
			local total = 0
			for round = 1, 300 do
				local short = coroutine.wrap(function(a, b) return a * b end)
				total = total + short(round, 2)
			end
			for index = 2, 300, 2 do
				local done, count = coroutine.resume(threads[index], index)
				total = total + count
			end
			return total`,
		`local function deep(n) if n == 0 then return 0 end return 1 + deep(n - 1) end
			local total = 0
			for round = 1, 20 do
				local done, depth = coroutine.resume(coroutine.create(deep), round * 100)
				local done2, shallow = coroutine.resume(coroutine.create(deep), 3)
				total = total + depth + shallow
			end
			return total`,
		`local log = {}
			for round = 1, 100 do
				local failing = coroutine.create(function(a) local kept = {a}; error("stop " .. kept[1]) end)
				local done, message = coroutine.resume(failing, round)
				local fine = coroutine.create(function(...) return select("#", ...), ... end)
				local done2, count, first = coroutine.resume(fine)
				log[#log + 1] = (done and "ok" or "failed") .. ":" .. coroutine.status(failing) .. ":"
					.. tostring(count) .. ":" .. tostring(first)
			end
			return #log, log[1], log[100], (select(2, coroutine.close(coroutine.create(print))))`,
		`local function generator(limit)
				return coroutine.wrap(function() for value = 1, limit do coroutine.yield(value) end end)
			end
			local total = 0
			for round = 1, 200 do
				for value in generator(round % 7 + 1) do total = total + value end
			end
			return total`,
		`local closers = 0
			local function scoped(a)
				local guard <close> = setmetatable({}, {__close = function() closers = closers + 1 end})
				local b = coroutine.yield(a)
				return b
			end
			local total = 0
			for round = 1, 200 do
				local thread = coroutine.create(scoped)
				local done, first = coroutine.resume(thread, round)
				if round % 2 == 0 then coroutine.close(thread) else coroutine.resume(thread, 1) end
				total = total + first
			end
			return total, closers`,
	}
}
