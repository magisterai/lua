package lua

func init() {
	// the reference also looks for C modules, and its paths are those of the machine it was built
	// for: each chunk leaves the two searchers both runtimes have and sets the paths itself.
	const setup = `while #package.searchers > 2 do table.remove(package.searchers) end
			package.path, package.cpath = "./?.lua;./?/init.lua", ""
			`
	chunks := []string{
		`return pcall(require, "no_such_module")`,
		`return pcall(require, "no.such.module")`,
		`package.preload.pre = function(name, data) return {name = name, data = data} end
			local m, d = require("pre")
			return m.name, m.data, d, require("pre") == m, select("#", require("pre")), package.loaded.pre == m`,
		`package.preload.sets = function(name) package.loaded[name] = "set by module" end
			package.preload.none = function() end
			package.preload.no = function() return false end
			local first, second = require("no"), require("no")
			return require("sets"), require("none"), package.loaded.none, first, second, package.loaded.no`,
		`return require("string") == string, require("_G") == _G, require("package") == package,
			package.loaded.math == math, package.loaded.coroutine == coroutine, package.loaded.table == table,
			package.loaded.utf8 == utf8, package.loaded.debug == debug, package.loaded.print`,
		`return package.config, type(package.path), type(package.cpath), type(package.searchers), #package.searchers,
			type(package.preload), type(package.loaded), next(package.preload)`,
		`local a, b = package.searchpath("a.b", "./?.x;./?/y")
			local c, d = package.searchpath("a.b", "?", "", "!")
			local e, f = package.searchpath("a-b", "?;?", "-", "+")
			local g, h = package.searchpath("x", "")
			return a, b, c, d, e, f, g, h`,
		`return pcall(package.searchpath)`,
		`return pcall(package.searchpath, "a")`,
		`return pcall(package.searchpath, {}, "a")`,
		`return package.loadlib("a", "b")`,
		`return pcall(package.loadlib, "a")`,
		`return pcall(require)`,
		`return pcall(require, {})`,
		`return pcall(require, 5)`,
		`table.insert(package.searchers, function(name)
				if name == "custom" then return function(n, extra) return "custom:" .. n .. ":" .. extra end, "extra" end
				return 7
			end)
			local value, data = require("custom")
			return value, data, pcall(require, "other")`,
		`table.insert(package.searchers, 1, function(name) return {} end)
			return pcall(require, "still_none")`,
		`package.path = nil
			return pcall(require, "needs_a_path")`,
		`package.preload.kept = function() return "kept" end
			local m = require("kept")
			package.loaded = {}
			return require("kept") == m, package.loaded.kept`,
		`package.searchers = nil
			return pcall(require, "anything")`,
		`package.preload.failing = function() error("raised while loading", 0) end
			local ok, message = pcall(require, "failing")
			return ok, message, package.loaded.failing`,
		`package.preload.bit = function(name, where) return name .. " from " .. where end
			local function inside() return require("bit") end
			return inside(), debug.getinfo(require, "S").what, select(2, pcall(package.searchpath, 1, {}))`,
	}
	for index := range chunks {
		chunks[index] = setup + chunks[index]
	}
	conformanceSources["package"] = chunks
}
