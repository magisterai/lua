package benchmarks

import "strings"

func init() {
	All = append(All,
		Workload{Name: "WhileLoop", Iterations: 4096, Expected: 8386560, Source: `return function(limit)
			local total,index=0,0; while index<limit do total=total+index; index=index+1 end; return total end`},
		Workload{Name: "Float", Iterations: 4096, Expected: 4096, Source: `return function(limit)
			local total=0.5; for _=1,limit do total=total+0.25 end
			if total==limit*0.25+0.5 then return limit end; return -1 end`},
		Workload{Name: "Branches", Iterations: 4096, Expected: 5461, Source: `return function(limit)
			local total=0; for index=1,limit do
			if index%3==0 then total=total+2 else total=total+1 end end; return total end`},
		Workload{Name: "ArrayWrite", Input: "array", Iterations: 4096, Expected: 4096*4097/2 + 4096*7,
			Source: `return function(items,limit) local total=0
			for index=1,limit do items[index]=index+7; total=total+items[index] end; return total end`},
		Workload{Name: "HashMiss", Input: "field", Iterations: 4096, Expected: 4096,
			Source: `return function(item,limit) local total=0
			for _=1,limit do if item.missing==nil then total=total+1 end end; return total end`},
		Workload{Name: "Sparse", Input: "sparse", Iterations: 4096, Expected: 8390656,
			Source: `return function(items,limit) local total=0
			for index=1,limit do total=total+items[index*2] end; return total end`},
		Workload{Name: "GenericFor", Input: "array", Base: true, Iterations: 4096, Expected: 8390656,
			Source: `return function(items,limit) local total=0
			for _,value in ipairs(items) do total=total+value end; return total end`},
		Workload{Name: "ClosureCall", Iterations: 4096, Expected: 4096*4095/2 + 4096*7, Source: `local offset=7
			local function increment(value) return value+offset end; return function(limit)
			local total=0; for index=0,limit-1 do total=total+increment(index) end
			return total end`},
		Workload{Name: "MethodCall", Base: true, Iterations: 4096, Expected: 8390656,
			Source: `local Counter={}; Counter.__index=Counter
			function Counter:add(value) self.total=self.total+value end
			local counter=setmetatable({total=0},Counter)
			return function(limit) counter.total=0
			for index=1,limit do counter:add(index) end; return counter.total end`},
		Workload{Name: "TailCall", Iterations: 128, Expected: 8256, Source: `local function sum(depth,total)
			if depth==0 then return total end; return sum(depth-1,total+depth) end
			return function(limit) return sum(limit,0) end`},
		Workload{Name: "Varargs", Iterations: 4096, Expected: 8407040, Source: `local function pass(...) return ... end
			return function(limit) local total=0; for index=0,limit-1 do
			local first,second,third=pass(index,2,3); total=total+first+second+third end
			return total end`},
		Workload{Name: "MultipleResults", Iterations: 4096, Expected: 16777216,
			Source: `local function pair(value) return value,value+1 end; return function(limit)
			local total=0; for index=0,limit-1 do local first,second=pair(index)
			total=total+first+second end; return total end`},
		Workload{Name: "StringCompare", Iterations: 4096, Expected: 4096, Source: `return function(limit)
			local total=0; local first,second="a shared prefix: alpha","a shared prefix: beta"
			for _=1,limit do if first<second then total=total+1 end end; return total end`},
		Workload{Name: "ProtectedSuccess", Base: true, Iterations: 4096, Expected: 8390656,
			Source: `local function increment(value) return value+1 end; return function(limit)
			local total=0; for index=0,limit-1 do local ok,value=pcall(increment,index)
			if not ok then return -1 end; total=total+value end; return total end`},
		Workload{Name: "ProtectedFailure", Base: true, Iterations: 256, Expected: 32640,
			Source: `local function fail(value) error(value) end; return function(limit)
			local total=0; for index=0,limit-1 do local ok,value=pcall(fail,index)
			if ok then return -1 end; total=total+value end; return total end`},
		Workload{Name: "HostReentry", Input: "reentry", Iterations: 4096, Expected: 8390656,
			Source: `local function increment(value) return value+1 end; return function(limit,invoke)
			local total=0; for index=0,limit-1 do total=total+invoke(increment,index) end
			return total end`},
		Workload{Name: "TableFields", Iterations: 4096, Expected: 4096 * 4097, Source: `return function(limit)
			local total=0; for index=1,limit do local point={x=index,y=index}
			total=total+point.x+point.y end; return total end`},
		Workload{Name: "TableList", Iterations: 4096, Expected: 4096 * 4097, Source: `return function(limit)
			local total=0; for index=1,limit do local item={index,index,index}
			total=total+item[1]+item[3] end; return total end`},
		Workload{Name: "TableAppend", Iterations: 4096, Expected: 4096, Source: `return function(limit)
			local items={}; for index=1,limit do items[#items+1]=index end; return #items end`},
		Workload{Name: "CoroutineWrap", Coroutines: true, Iterations: 1024, Expected: 1024*1025/2 + 1024,
			Source: `return function(limit) local body=function(value) return value+1 end; local total=0
			for index=1,limit do total=total+coroutine.wrap(body)(index) end; return total end`},
		Workload{Name: "CoroutineSwitch", Coroutines: true, Iterations: 4096, Expected: 4096 * 4097 / 2,
			Source: `return function(limit) local step=coroutine.wrap(function() local value=0
			while true do value=value+1; coroutine.yield(value) end end)
			local total=0; for index=1,limit do total=total+step() end; return total end`},
		Workload{Name: "ClosureAllocation", Collect: true, Iterations: 128, Expected: 8128,
			Source: `return function(limit) local total=0; for index=0,limit-1 do
			local value=index; local read=function() return value end; total=total+read() end
			return total end`},
		Workload{Name: "TableAllocation", Collect: true, Iterations: 128, Expected: 8128,
			Source: `return function(limit) local total=0; for index=0,limit-1 do
			local item={field=index}; total=total+item.field end; return total end`},
		Workload{Name: "ShortStrings", Collect: true, Iterations: 128, Expected: 402,
			Source: `return function(limit) local total=0; for index=0,limit-1 do
			total=total+#("x"..index) end; return total end`},
		Workload{Name: "LongStrings", Collect: true, Iterations: 128, Expected: 65810,
			Source: `return function(limit) local total=0; local prefix="` + strings.Repeat("x", 512) + `"
			for index=0,limit-1 do total=total+#(prefix..index) end; return total end`},
	)
}
