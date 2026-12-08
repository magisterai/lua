package lua

// a state that held many objects and dropped them gives their slots out again and lets go of
// the room it no longer needs. every case here makes a peak of objects, drops most or all of
// them, goes on allocating, and then checks what was kept and what was made afterwards.
func init() {
	conformanceSources["objects after a peak"] = []string{
		`local total = 0
			for round = 1, 3 do
				local tables, strings, functions = {}, {}, {}
				for index = 1, 20000 do
					tables[index], strings[index] = {index, name = round}, "peak " .. round .. " " .. index
					functions[index] = function() return index + round end
				end
				total = total + tables[20000][1] + #strings[777] + functions[4321]()
				tables, strings, functions = nil, nil, nil
				collectgarbage()
				for index = 1, 5000 do
					local item = {index, text = "after " .. index % 11, read = function() return index end}
					total = total + item.read() % 3 + #item.text
				end
			end
			return total`,
		`local kept = {}
			do
				local all = {}
				for index = 1, 30000 do all[index] = {index, tag = "t" .. index % 5} end
				for index = 37, 30000, 37 do kept[#kept + 1] = all[index] end
			end
			collectgarbage()
			local churn = 0
			for index = 1, 30000 do local item = {index, index}; churn = churn + #item end
			collectgarbage()
			local sum = 0
			for _, item in ipairs(kept) do sum = sum + item[1] + #item.tag end
			return #kept, sum, churn`,
		`local weak = setmetatable({}, {__mode = "v"})
			local strong = {}
			for index = 1, 20000 do
				local item = {index}
				weak[index] = item
				if index % 100 == 0 then strong[#strong + 1] = item end
			end
			collectgarbage()
			local alive, sum = 0, 0
			for index = 1, 20000 do if weak[index] then alive = alive + 1; sum = sum + weak[index][1] end end
			for index = 1, 20000 do local item = {index}; weak[index % 50 + 1] = item end
			strong = nil
			collectgarbage()
			local left = 0
			for _ in pairs(weak) do left = left + 1 end
			return alive, sum, left`,
		`local threads = {}
			for index = 1, 3000 do
				threads[index] = coroutine.create(function(first) local second = coroutine.yield(first + index)
					return second * 2 end)
				coroutine.resume(threads[index], 1)
			end
			local kept = {}
			for index = 100, 3000, 100 do kept[#kept + 1] = threads[index] end
			threads = nil
			collectgarbage()
			local total = 0
			for index = 1, 3000 do
				local thread = coroutine.wrap(function() coroutine.yield(index); return index end)
				total = total + thread() % 2
			end
			collectgarbage()
			for position, thread in ipairs(kept) do
				local done, value = coroutine.resume(thread, position)
				total = total + (done and value or -1000) + (coroutine.status(thread) == "dead" and 1 or 0)
			end
			return total`,
		`local names = {}
			for index = 1, 20000 do names[index] = "name " .. index end
			local first, last = names[1], names[20000]
			names = nil
			collectgarbage()
			local same, count = 0, {}
			for index = 1, 20000 do
				local text = "name " .. index
				if index == 1 and text == first then same = same + 1 end
				if index == 20000 and text == last then same = same + 1 end
				count[text] = (count[text] or 0) + 1
			end
			local keys = 0
			for _ in pairs(count) do keys = keys + 1 end
			return same, keys, count[first], count["name 9999"]`,
		`local ran, garbage = 0, 0
			for index = 1, 4000 do
				setmetatable({}, {__gc = function() ran = ran + 1; garbage = garbage + #{index, index} end})
			end
			collectgarbage()
			collectgarbage()
			local after = {}
			for index = 1, 4000 do after[index % 20 + 1] = {index, function() return index end} end
			return ran, garbage, after[1][1], after[20][2]()`,
		`local function fill(count)
				local list = {}
				for index = 1, count do list[index] = {value = index, read = function() return index end} end
				return list
			end
			local sizes, total = {50000, 10, 30000, 1, 20000, 100}, 0
			for _, size in ipairs(sizes) do
				local list = fill(size)
				total = total + list[size].value + list[1].read() + #list
				list = nil
				collectgarbage("step")
				collectgarbage("step")
			end
			return total`,
	}
}
