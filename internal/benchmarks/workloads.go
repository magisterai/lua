// Package benchmarks defines shared, result-checked workloads for our tests and optional reference harness.
// It has no dependency on the runtime or reference implementations.
package benchmarks

type Workload struct {
	Name       string
	Source     string
	Input      string
	Iterations int
	Expected   int64
	Base       bool
	Collect    bool
}

var All = []Workload{
	{Name: "Numeric", Input: "", Iterations: 4096, Expected: 8386560, Source: `return function(limit)
		local total,index=0,0
		while index<limit do total=total+index; index=index+1 end
		return total
	end`},
	{Name: "Array", Input: "array", Iterations: 4096, Expected: 8390656, Source: `return function(items,limit)
		local total,index=0,0
		while index<limit do index=index+1; total=total+items[index] end
		return total
	end`},
	{Name: "Field", Input: "field", Iterations: 4096, Expected: 28672, Source: `return function(item,limit)
		local total,index=0,0
		while index<limit do total=total+item.field; index=index+1 end
		return total
	end`},
	{Name: "LuaCall", Iterations: 4096, Expected: 8390656,
		Source: `local function increment(value) return value+1 end
		return function(limit)
			local total,index=0,0
			while index<limit do total=total+increment(index); index=index+1 end
			return total
		end`},
	{Name: "HostCall", Input: "host", Iterations: 4096, Expected: 8390656, Source: `return function(limit,increment)
		local total,index=0,0
		while index<limit do total=total+increment(index); index=index+1 end
		return total
	end`},
}

func Find(name string) Workload {
	for _, workload := range All {
		if workload.Name == name {
			return workload
		}
	}
	panic("unknown workload: " + name)
}
