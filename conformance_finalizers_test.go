package lua

func init() {
	recorder := `local log = ""
		local function gc(name) return setmetatable({}, {__gc = function(self) log = log .. name .. " " end}) end
		`
	conformanceSources["finalizers"] = []string{
		recorder + `do local a = gc("a"); local b = gc("b") end; collectgarbage(); return log`,
		recorder + `do local x1 = gc("1"); local x2 = gc("2"); local x3 = gc("3") end; collectgarbage(); return log`,
		recorder + `local kept = gc("kept"); do local dropped = gc("dropped") end; collectgarbage(); return log`,
		recorder + `local function make() local inner = gc("inner"); return 1 end; make(); collectgarbage(); return log`,
		recorder + `do local a = gc("a") end; collectgarbage(); collectgarbage(); return log`,
		`local saved
			do local r = setmetatable({}, {__gc = function(self) saved = self end}) end
			collectgarbage(); local first = type(saved); saved = nil; collectgarbage(); return first, saved`,
		`local saved
			do local r = setmetatable({value = 42}, {__gc = function(self) saved = self end}) end
			collectgarbage(); return saved.value`,
		`local log = ""; local meta = {}
			do local x = setmetatable({}, meta); meta.__gc = function() log = log .. "late" end end
			collectgarbage(); return log`,
		`do local e = setmetatable({}, {__gc = function() error("in gc") end}) end; return pcall(collectgarbage)`,
		`do local n = setmetatable({}, {__gc = true}) end; collectgarbage(); return "ok"`,
		`local log = ""
			do local g = setmetatable({}, {__gc = function() collectgarbage(); log = log .. "nested" end}) end
			collectgarbage(); return log`,
		`local count = 0; local meta
			meta = {__gc = function(self) count = count + 1; if count < 3 then setmetatable(self, meta) end end}
			do local z = setmetatable({}, meta) end
			collectgarbage(); collectgarbage(); collectgarbage(); collectgarbage(); return count`,
		`local seen = ""
			local child = {name = "child"}
			do local parent = setmetatable({child = child}, {__gc = function(self) seen = self.child.name end}) end
			child = nil; collectgarbage(); return seen`,
		`local weak = setmetatable({}, {__mode = "v"}); local ran = false
			do local object = setmetatable({}, {__gc = function() ran = true end}); weak[1] = object end
			collectgarbage(); return ran, weak[1] == nil`,
		`local count = 0
			for index = 1, 50 do setmetatable({}, {__gc = function() count = count + 1 end}) end
			collectgarbage(); return count`,
		`local value; local meta = {__gc = function(self) value = getmetatable(self) ~= nil end}
			do local t = setmetatable({}, meta) end; collectgarbage(); return value`,
		`local order = ""
			local function gc(name) return setmetatable({}, {__gc = function() order = order .. name end}) end
			do local a = gc("a"); local b = gc("b"); setmetatable(a, getmetatable(a)) end
			collectgarbage(); return order`,
	}
}
