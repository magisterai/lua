package lua

import "strings"

// each source is run under a line hook, and the lines the hook is given are compared with the
// reference's, with the message of the error when the source raises one. statements here span
// lines in every way a statement can, because the reference gives an instruction the line of the
// last token it had read when it made the instruction, and that is seldom the line a statement
// begins on. the first ten are the cases of the reference's own db.lua.
//
// four shapes are left out because the lines differ and are known to: a concatenation of
// locals, which the reference copies one at a time; a table constructor, whose list items the
// reference stores when it reads the closing brace; and a generic loop whose do is on a line of
// its own.
func init() {
	const trace = `local lines = {}
			local f = assert(load(SOURCE))
			debug.sethook(function(event, line) lines[#lines + 1] = line end, "l"); local ok, message = pcall(f); debug.sethook()
			return table.concat(lines, " "), ok or message`
	var chunks []string
	for _, source := range []string{
		"if\nmath.sin(1)\nthen\n  a=1\nelse\n  a=2\nend\n",
		"local function foo()\nend\nfoo()\nA = 1\nA = 2\nA = 3\n",
		"--\nif nil then\n  a=1\nelse\n  a=2\nend\n",
		"a=1\nrepeat\n  a=a+1\nuntil a==3\n",
		" do\n  return\nend\n",
		"local a\na=1\nwhile a<=3 do\n  a=a+1\nend\n",
		"while math.sin(1) do\n  if math.sin(1)\n  then break\n  end\nend\na=1",
		"for i=1,3 do\n  a=i\nend\n",
		"for i,v in pairs{'a','b'} do\n  a=tostring(i) .. v\nend\n",
		"for i=1,4 do a=1 end",
		"local a, b = 1, 2\nlocal c = a\n  <\n  b\nreturn c",
		"local t = {x = {y = 1}}\nlocal v = t\n  .x\n  .y\nreturn v",
		"local function f(...) return ... end\nlocal v = f(\n  1,\n  2\n)\nreturn v",
		"local function f(...) return ... end\nlocal function g() return 1 end\nlocal v = f(\n  g(),\n  g()\n)\nreturn v",
		"local t = {m = function(self, a) return a end}\nlocal v = t\n  :m(\n   1\n  )\nreturn v",
		"local a, b, c = 1, 2, 3\nlocal v = a\n  + b\n  * c\nreturn v",
		"local a, b, c = 1, 2, 3\nlocal v = a +\n  b *\n  c\nreturn v",
		"local a, b\na,\nb =\n 1,\n 2\nreturn a",
		"local t = {}\nt\n [1]\n =\n 5\nreturn t",
		"local t = {}\nt.x\n =\n 5\nreturn t",
		"local a, b = 1, 2\nif a\n  < b\nthen\n  a = 3\nend\nreturn a",
		"local a, b = 1, 2\nif a\n  and b\n  and a == 1\nthen\n  a = 3\nend\nreturn a",
		"local i = 0\nwhile i\n  < 2\ndo\n  i = i + 1\nend\nreturn i",
		"local i = 0\nrepeat\n  i = i + 1\nuntil i\n  >= 2\nreturn i",
		"local s = 0\nfor i =\n  1,\n  2\ndo\n  s = s + i\nend\nreturn s",
		"local a, b = 1, 2\nreturn\n  a +\n  b",
		"local function f(...) return ... end\nreturn f(\n  1\n)",
		"local f = function(a)\n  return a\nend\nreturn f(1)",
		"local function f(a)\n  return a\nend\nlocal v = f(\n  2)\nreturn v",
		"local a = 1\nlocal v = -\n  a\nreturn v",
		"local a = 1\nlocal v = not\n  a\nreturn v",
		"local t = {}\nlocal v = #\n  t\nreturn v",
		"local a, b = 1, 2\nlocal v = (\n  a + b\n)\nreturn v",
		"x = 1\ny = x\n  + x\nreturn y",
		"g = function(...) return ... end\nlocal v = g(\n  1,\n  2)\nreturn v",
		"local t = {f = function() return {g = function() return 1 end} end}\nlocal v = t\n  .f()\n  .g()\nreturn v",
		"local function f(s) return s end\nlocal v = f\n  'x'\nreturn v",
		"local a, b = nil, 2\nlocal v = a\n  or b\nreturn v",
		"local a, b, c = true, 1, 2\nlocal v = a\n  and b\n  or c\nreturn v",
		"local a, b = 1, 1\nlocal v = a\n  ==\n  b\nreturn v",
		"local a, b = 1, 1\nlocal v = a\n  ~=\n  b\nreturn v",
		"local a = 1\nlocal function f()\n  return a\n    + 1\nend\nreturn f()",
		"local a, b, c\na, b, c = 1,\n  2,\n  3\nreturn a",
		"local function f(...) end\nf(\n  1,\n  2\n)\nreturn 1",
		"local a = 1\nlocal f = function()\n  return a\nend\nreturn f()",
		"local function f(...)\n  return select('#',\n    ...)\nend\nreturn f(1, 2)",
		"local t = {a = 1}\nlocal v = t.a\n  + t.a\n  + t.a\nreturn v",
		"local t = {}\nlocal function k() return 1 end\nt[k()]\n  = k()\nreturn t",
		"local function f(...) return ... end\nlocal v = f(\n  f(\n    1\n  )\n)\nreturn v",
		"local a = 2\nif a == 1 then\n  a = 0\nelseif a\n  == 2\nthen\n  a = 5\nelse\n  a = 6\nend\nreturn a",
		"local i = 0\n::top::\ni = i + 1\nif i < 3 then\n  goto top\nend\nreturn i",
		"local i = 0\nwhile true do\n  i = i + 1\n  if i > 1 then\n    break\n  end\nend\nreturn i",
		"do\n  local x <close> = setmetatable({}, {__close = function() end})\n  local y = 1\nend\nreturn 1",
		"function f()\n  return 1\nend\nreturn f()",
		"local t = {}\nfunction t.f()\n  return 1\nend\nreturn t.f()",
		"local t = {u = {}}\nfunction t.u:f()\n  return 1\nend\nreturn t.u:f()",
		"function a.x.y ()\na=a+1\nend",
		"global function gf()\n  return 1\nend\nreturn gf()",
		"_ENV = 1\nif not b then\n  x = 1\nend",
		"local c = 1\nif not\n b\nthen\n c = 2\nend\nreturn c",
		"local function f() return true end\nif f(\n)\nthen\n f()\nend\nreturn 1",
		"local a = true\nif a\nthen\n a = 1\nend\nreturn a",
		"local a = false\nif not a\nthen\n a = 1\nend\nreturn a",
		"local t = {x = true}\nif t\n .x\nthen\n t = 1\nend\nreturn t",
		"local a = false\nif a then\n a = 1\nelse\n a = 2\nend\nreturn a",
		"local a = 2\nif a == 1 then\n a = 10\nelseif a == 2 then\n a = 20\nelseif a == 3 then\n a = 30\nend\nreturn a",
		"local n = 0\nlocal function f() n = n + 1 return n < 3 end\nwhile f(\n)\ndo\n local x = n\nend\nreturn n",
		"local i = 0\nwhile true do\n i = i + 1\n if i > 2 then break end\nend\nreturn i",
		"local s = 0\nfor i = 1, 2 do\n for j = 1, 2 do\n  s = s + j\n end\nend\nreturn s",
		"local a, b = 1, 2\nreturn a,\n b,\n a + b",
		"local t = {x = 1}\nreturn t\n .x",
		"local function f() return 1 end\nlocal a, b, c =\n f(),\n 2,\n f()\nreturn a",
		"local a,\n b,\n c\nreturn a",
		"local t = {}\nlocal function f() return 1 end\nt.a,\nt.b =\n f(),\n f()\nreturn t",
		"local function f() return 1 end\nga,\ngb =\n f(),\n f()\nreturn ga",
		"local u = {}\nlocal function g()\n u.x =\n  1\n u = \n  nil\nend\ng()",
		"local s = 'x'\nlocal v = s\n :rep(2)\n :upper()\nreturn v",
		"local function f(t) return t end\nlocal v = f {\n 1,\n 2\n}\nreturn v",
		"local function f(t) return t end\nlocal v = f\n 'str'\nreturn v",
		"local function f(g) return g() end\nlocal v = f(function()\n return 1\nend)\nreturn v",
		"local function f() return 1 end\nlocal v = f()\n + f()\n * f()\nreturn v",
		"local function f() return 1 end\nlocal v = f()\n < f()\nreturn v",
		"local t = {x = 1}\nlocal v = -t\n .x\nreturn v",
		"local t = {{5}}\nlocal i = 1\nlocal v = t[\n i\n ][\n i]\nreturn v",
		"local function f() return 'a' end\nlocal v = 'x' ..\n f() ..\n 'y'\nreturn v",
		"local function f() return 1 end\nlocal v = f()\n and f()\n or f()\nreturn v",
		"local i = 0\nrepeat\n local j = i\n local function k() return j end\n i = i + 1\nuntil\n i > 1\nreturn i",
		"local a = 1\ndo\n local b = 2\n a = b\nend\nreturn a",
		"local f\ndo\n local b = 2\n f = function() return b end\nend\nreturn f()",
		"local i = 0\n::top::\ni = i + 1\nif i < 3 then goto top end\nreturn i",
		"local a = 1;\nreturn a;",
		"local function f() end\nf()\nf()\n",
		"local function f(...)\n local a, b = ...\n return a\nend\nreturn f(1, 2)",
		"local function f(...)\n return ...\nend\nreturn (f(1, 2))",
		"local t = nil\nlocal v = t\n .x",
		"local a, b = 1, {}\nlocal v = a\n <\n b",
		"local a = {}\nlocal v = a\n +\n 1",
		"local t = {}\nt.x\n .y\n = 1",
		"local f\nf(\n 1,\n 2\n)",
		"local t = {}\nt\n :nomethod(\n 1\n )",
		"local a = 'x'\nlocal v = a ..\n {} ..\n 'y'",
		"local t\nlocal v = {\n t.x,\n}",
		"local a\nreturn a.b\n .c",
		"local a\nfor i = 1,\n a\ndo end",
		"x = nil\nlocal v = #\n x",
		"local a\na.b = \n 1",
	} {
		chunks = append(chunks, strings.Replace(trace, "SOURCE", quoteLua(source), 1))
	}
	conformanceSources["lines of a statement"] = chunks
}
