package library

func init() {
	// a chunk works on a file of its own and removes it, and never returns its name.
	const setup = `local name = os.tmpname()
			local function with(contents, mode)
				local file <close> = assert(io.open(name, "w"))
				file:write(contents)
				file:close()
				return assert(io.open(name, mode or "r"))
			end
			local function clean(...)
				os.remove(name)
				local results = table.pack(...)
				for index = 1, results.n do
					if type(results[index]) == "string" then
						results[index] = results[index]:gsub(name, "NAME", 1, true):gsub("0x%x+", "ADDRESS")
					elseif type(results[index]) == "userdata" then
						results[index] = io.type(results[index])
					end
				end
				return table.unpack(results, 1, results.n)
			end
			`
	chunks := []string{
		`local file = with("")
			return clean(io.type(file), io.type(io.stdout), io.type(42), io.type(nil), tostring(file), file:close(),
				io.type(file), tostring(file), pcall(io.type))`,
		// positions are counted in a binary file, where a line end is one byte on every system.
		`local file = assert(io.open(name, "wb"))
			local written = file:write("one\n", 2, " ", 3.5, "\n") == file
			return clean(written, file:seek("cur"), file:seek("set", 2), file:seek("end"), file:seek("cur", -3),
				file:close(), pcall(file.write, file, "x"))`,
		`local file = with("line one\n12 0x1F -7.5e1 nope\nlast")
			return clean(file:read(), file:read("n", "n"), file:read("n"), file:read("l"), file:read("L"),
				file:read("l"), file:read("l"), file:read("a"), file:read("a"), file:read("n"), file:read(0))`,
		`local file = with("abcdefghij")
			return clean(file:read(0), file:read(3), file:read(2, 2), file:read(10), file:read(1), file:read(0),
				file:seek("set", 4), file:read(1), file:seek("cur"), file:seek("cur", -2), file:read(2),
				file:seek("end", -1), file:read("a"))`,
		`local file = with("a\n\nb\r\nlast")
			return clean(file:read("L"), file:read("l"), file:read("L"), file:read("l", "l"), file:read("L"))`,
		`local file = with("0x10 1e2 .5 5. -.e 0x 1e+ - +7 99999999999999999999 0x1p4 1 2")
			return clean(file:read("n", "n", "n", "n"), file:read("n"), file:read(3), file:read("n"), file:read(1),
				file:read("n"), file:read("n", "n", "n", "n", "n", "n"))`,
		`local file = with("  \n\t 42abc")
			return clean(file:read("n"), file:read("a"), file:read("n"), math.type(with("7"):read("n")),
				math.type(with("7.0"):read("n")), with("nan"):read("n"), with("inf"):read("n"), with(""):read("n"))`,
		`local file = with(string.rep("1", 250) .. " 5")
			return clean(file:read("n"), #file:read("a"))`,
		`local file = with("text")
			local function message(...) return (select(2, pcall(...))) end
			return clean(message(file.read, file, "x"), message(file.read, file, "*x"), message(file.read, file, {}),
				message(file.read, file, 1, ""), message(file.read, file, true), message(file.read, file, 1.5),
				file:read("*l"), message(file.seek, file, "bad"), message(file.seek, file, "set", 1.5),
				message(file.seek, file, "set", {}), message(file.setvbuf, file, "x"), message(file.setvbuf, file),
				message(file.setvbuf, file, "no", {}), file:setvbuf("no"), file:setvbuf("full", 100), file:setvbuf("line"),
				message(file.write, file, {}), message(file.write, file, "a", nil))`,
		`local file = with("text")
			return clean(pcall(function() return file:read("x") end))`,
		`local file = with("text")
			return clean(pcall(function() return file:seek("bad") end))`,
		`local file = with("text")
			return clean(pcall(function() return file:write({}) end))`,
		`local file = with("text")
			return clean(pcall(function() return io.close(5) end))`,
		`local file = with("text")
			return clean(pcall(function() return file.read() end))`,
		`return clean(pcall(function() return io.open("x", "bad") end))`,
		`return clean(pcall(function() return io.lines(name .. ".missing") end))`,
		`return clean(pcall(function() return io.read("x") end))`,
		`return clean(pcall(function() return io.write({}) end))`,
		`return clean(pcall(function() return io.output({}) end))`,
		`return clean(pcall(function() return io.popen("true", "x") end))`,
		`local file = with("text")
			local wrote, message, number = file:write("x")
			return clean(wrote, type(message), type(number), file:read("a"))`,
		`local file = assert(io.open(name, "w"))
			local read, message, number = file:read()
			return clean(read, type(message), type(number), file:write("x") == file)`,
		`with("first\nsecond\n\nfourth"):close()
			local lines, lengths = {}, {}
			for line in io.lines(name) do lines[#lines + 1] = line end
			for line in io.lines(name, "L") do lengths[#lengths + 1] = #line end
			return clean(#lines, table.concat(lines, "|"), table.concat(lengths, ","))`,
		`with("0123456789\n"):close()
			local seen = {}
			for a, b, c in io.lines(name, 1, 2, "n") do seen[#seen + 1] = a .. "/" .. b .. "/" .. tostring(c) end
			for a, b in io.lines(name, 4, "l") do seen[#seen + 1] = a .. "/" .. tostring(b) end
			return clean(table.concat(seen, ","))`,
		`local file = with("a\nb\nc")
			local seen = {}
			for line in file:lines() do seen[#seen + 1] = line end
			return clean(table.concat(seen), io.type(file), file:read(), file:close())`,
		`with("a\nb"):close()
			local next, state, control, closing = io.lines(name)
			local first = next()
			local kind = io.type(closing)
			closing:close()
			return clean(type(next), state, control, kind, first, pcall(next))`,
		`with("only"):close()
			local next = io.lines(name)
			return clean(next(), next(), pcall(next))`,
		`with("only"):close()
			local bad, unreadable = io.lines(name, "x"), io.lines(name, 0, {})
			local missing = select(2, pcall(io.lines, name .. ".missing"))
			local ok, message = pcall(bad)
			return clean(ok, message, missing, pcall(unreadable))`,
		`with("only"):close()
			local seen = {}
			for line in io.lines(name, "x") do seen[#seen + 1] = line end`,
		`with(string.rep("line\n", 10)):close()
			local formats = {}
			for index = 1, 250 do formats[index] = 0 end
			local fits = pcall(io.lines, name, table.unpack(formats))
			formats[251] = 0
			return clean(fits, pcall(io.lines, name, table.unpack(formats)))`,
		`local file = with("x\ny")
			local next = file:lines("n")
			return clean(pcall(next))`,
		`with("kept"):close()
			do
				local file <close> = io.open(name)
				kept = file
			end
			return clean(io.type(kept), pcall(kept.read, kept))`,
		`with("old contents"):close()
			local file = io.open(name, "r+")
			file:write("NEW")
			file:seek("set")
			return clean(file:read("a"), file:close())`,
		`with("old"):close()
			local file = io.open(name, "a+")
			file:write(" and new")
			file:seek("set")
			return clean(file:read("a"), file:close())`,
		`with("old"):close()
			local file = io.open(name, "w+")
			local empty = file:read("a")
			file:write("abc")
			file:seek("set", 1)
			return clean(empty, file:read("a"), file:close())`,
		`with("ab"):close()
			local file = io.open(name, "r+b")
			return clean(file:read(1), file:seek("cur"), file:write("X") == file, file:seek("set"), file:read("a"))`,
		`return clean(pcall(io.open, name, "rz"), pcall(io.open, name, ""), pcall(io.open, name, "+r"),
				pcall(io.open, name, "rw"), pcall(io.open, name, "r+bx"), pcall(io.open), pcall(io.open, {}))`,
		`os.remove(name)
			local file, message, number = io.open(name)
			return clean(file, message, number, io.open(name .. "/inside", "w"))`,
		`local writer = assert(io.open(name, "w"))
			local reader = assert(io.open(name))
			writer:setvbuf("full", 2000)
			writer:write("x")
			local before = reader:read("a")
			writer:flush()
			local flushed = reader:read("a")
			writer:setvbuf("line")
			writer:write("y")
			local held = reader:read("a")
			writer:write("z\n")
			local line = reader:read("a")
			writer:setvbuf("no")
			writer:write("w")
			return clean(before, flushed, held, line, reader:read("a"), writer:close(), reader:close())`,
		`local writer = assert(io.open(name, "w"))
			writer:write(string.rep("x", 100))
			local reader = assert(io.open(name))
			local before = #reader:read("a")
			writer:close()
			return clean(before, #reader:read("a"))`,
		`local writer = assert(io.open(name, "w"))
			writer:write("kept by a file that is collected")
			writer = nil
			collectgarbage()
			collectgarbage()
			return clean(io.open(name):read("a"))`,
		`local previous = io.output()
			io.output(name)
			io.write("via the default ", 1, " ", 2.5, "\n")
			local kind, closed = io.type(io.output()), io.close()
			local after = io.type(io.output())
			local ok, message = pcall(io.write, "x")
			io.output(previous)
			return clean(kind, closed, after, ok, message, io.open(name):read("a"), io.output() == previous)`,
		`with("one\ntwo\n"):close()
			local previous = io.input()
			io.input(name)
			local first, second = io.read(), io.read("L")
			local third = io.read()
			local closed = io.input():close()
			local ok, message = pcall(io.read)
			local lines = pcall(io.lines)
			io.input(previous)
			return clean(first, second, third, closed, ok, message, lines)`,
		`with("a\nb\n"):close()
			local previous = io.input()
			io.input(name)
			local seen = {}
			for line in io.lines() do seen[#seen + 1] = line end
			local kind = io.type(io.input())
			io.input():close()
			io.input(previous)
			return clean(table.concat(seen), kind)`,
		`local file = with("x")
			local previous = io.input()
			local same = io.input(file) == file
			local read = io.read()
			io.input(previous)
			return clean(same, read, pcall(io.input, 5), pcall(io.output, {}), pcall(io.input, name .. ".missing"))`,
		`return clean(io.type(io.stdin), io.type(io.stdout), io.type(io.stderr), io.stdout:close(), io.stderr:close(),
				pcall(io.close, 5), getmetatable(io.stdout).__name, tostring(io.stdout):match("^file %(0x%x+%)$") ~= nil,
				io.input() == io.stdin, io.output() == io.stdout, io.stderr:write("") == io.stderr)`,
		`local file = io.tmpfile()
			file:write("temporary")
			file:seek("set")
			return clean(file:read("a"), io.type(file), file:close(), io.type(file))`,
		`local process = io.popen("echo from a command; exit 4")
			return clean(io.type(process), process:read("a"), process:close())`,
		`local process = io.popen("cat > /dev/null", "w")
			return clean(process:write("to a command") == process, process:close(), io.type(process),
				pcall(io.popen, "true", "rw"), pcall(io.popen))`,
		`local process = io.popen("kill -9 $$")
			return clean(process:read("a"), process:close())`,
		`local process = io.popen("printf 'a\\nb\\n'")
			local seen = {}
			for line in process:lines() do seen[#seen + 1] = line end
			return clean(table.concat(seen, "+"), process:seek(), process:close())`,
		`local file = with("x")
			local methods = getmetatable(file).__index
			local names = {}
			for key in pairs(methods) do names[#names + 1] = key end
			table.sort(names)
			return clean(table.concat(names, " "), getmetatable(file).__name, type(getmetatable(file).__gc),
				type(getmetatable(file).__close), pcall(methods.read, 5), pcall(methods.close))`,
		`local file = with("x")
			return clean(debug.setuservalue(file, 10), debug.getuservalue(file), debug.getuservalue(file, 1),
				select("#", debug.getuservalue(file)), debug.setuservalue(io.stdout, {}, 0), debug.getuservalue(file, 2^40))`,
		`local names = {}
			for key in pairs(io) do names[#names + 1] = key end
			table.sort(names)
			return clean(table.concat(names, " "))`,
	}
	for index := range chunks {
		chunks[index] = setup + chunks[index]
	}
	conformanceSources["io"] = chunks
}
