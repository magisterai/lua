package benchmarks

// the string workloads use only what lua 5.1 through 5.5 share, so that every reference engine
// runs them unchanged. each takes the iteration count and returns a checked integer.
func init() {
	All = append(All,
		Workload{Name: "StringMethod", Strings: true, Iterations: 4096, Expected: 20480,
			Source: `local text="hello"; return function(limit) local total=0
			for _=1,limit do total=total+text:len() end; return total end`},
		Workload{Name: "StringByte", Strings: true, Iterations: 4096, Expected: 415580,
			Source: `local text="hello world"; return function(limit) local total=0
			for index=1,limit do total=total+text:byte(index%11+1) end; return total end`},
		Workload{Name: "StringSub", Strings: true, Iterations: 4096, Expected: 12288,
			Source: `local text="hello world"; return function(limit) local total=0
			for index=1,limit do total=total+#text:sub(index%5+1,index%5+3) end; return total end`},
		Workload{Name: "StringFormat", Strings: true, Iterations: 1024, Expected: 8109,
			Source: `return function(limit) local total=0
			for index=1,limit do total=total+#string.format("%d:%s", index, "item") end; return total end`},
		Workload{Name: "StringFind", Strings: true, Iterations: 1024, Expected: 69632,
			Source: `local text=("lorem ipsum dolor sit amet "):rep(2).."needle"
			return function(limit) local total=0
			for _=1,limit do total=total+text:find("needle",1,true)+(text:find("d%a+r") or 0) end; return total end`},
		Workload{Name: "StringMatch", Strings: true, Iterations: 1024, Expected: 8192,
			Source: `local text="key=value"; return function(limit) local total=0
			for _=1,limit do local key,value=text:match("(%w+)=(%w+)"); total=total+#key+#value end
			return total end`},
		Workload{Name: "StringGsub", Strings: true, Iterations: 512, Expected: 2560,
			Source: `local text="the quick  brown fox jumps over"; return function(limit) local total=0
			for _=1,limit do local _,count=text:gsub("%s+","_"); total=total+count end; return total end`},
		Workload{Name: "StringGmatch", Strings: true, Iterations: 512, Expected: 3072,
			Source: `local text="the quick brown fox jumps over"; return function(limit) local total=0
			for _=1,limit do for word in text:gmatch("%a+") do total=total+1 end end; return total end`},
		Workload{Name: "StringUpper", Strings: true, Iterations: 1024, Expected: 30720,
			Source: `local text="the quick brown fox jumps over"; return function(limit) local total=0
			for _=1,limit do total=total+#text:upper() end; return total end`},
	)
}
