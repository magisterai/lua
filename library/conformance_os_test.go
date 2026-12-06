package library

func init() {
	conformanceSources["os"] = []string{
		`return os.date("!%Y-%m-%d %H:%M:%S", 0), os.date("!%c", 86400 * 365), os.date("!%x %X %p %r %D %F %R %T", 1e9)`,
		`return os.date("!%a %A %b %B %h %C %d %e %g %G %H %I %j %m %M %S %u %U %V %w %W %y %Y %%", 1234567890)`,
		`return os.date("!%Ec %EC %Ex %EX %Ey %EY %Od %Oe %OH %OI %Om %OM %OS %Ou %OU %OV %Ow %OW %Oy", 1234567890)`,
		`return os.date("!%n%t|", 0), #os.date("!%Z", 0), #os.date("%z"), type(os.date()), type(os.date("%c")),
			os.date("!", 0), os.date("!plain text", 0), #os.date("!" .. string.rep("%Y", 100), 0)`,
		`local seen = {}
			for _, year in ipairs({1970, 1999, 2000, 2004, 2005, 2010, 2020, 2021, 2024, 2026, 2032}) do
				for _, day in ipairs({1, 2, 3, 4, 363, 364, 365}) do
					local moment = os.time({year = year, month = 1, day = day, hour = 12})
					seen[#seen + 1] = os.date("%G-%V-%u %U %W %j %g", moment)
				end
			end
			return table.concat(seen, " | ")`,
		`return pcall(os.date, "%Q")`,
		`return pcall(os.date, "%E")`,
		`return pcall(os.date, "%Ez")`,
		`return pcall(os.date, "%")`,
		`return pcall(os.date, "%O")`,
		`return pcall(os.date, "%Oc")`,
		`return pcall(os.date, "x", {})`,
		`return pcall(os.date, "!%H", 1.5)`,
		`return os.date("!%H", 3600 * 5.0), pcall(os.date, "%c", "x"), pcall(os.date, "!%c", 2^60)`,
		`local t = os.date("!*t", 1234567890)
			local names = {}
			for key in pairs(t) do names[#names + 1] = key end
			table.sort(names)
			return t.year, t.month, t.day, t.hour, t.min, t.sec, t.wday, t.yday, t.isdst, table.concat(names, " ")`,
		`local t = os.date("*t", 1234567890)
			return os.time(t) == 1234567890, math.type(os.time(t)), os.date("*t", 0).isdst ~= nil,
				os.time({year = 2020, month = 1, day = 1, hour = 0}) == os.time({year = 2019, month = 12, day = 32, hour = 0})`,
		`local t = {year = 2021, month = 14, day = 35, hour = 25, min = 61, sec = 61}
			os.time(t)
			return t.year, t.month, t.day, t.hour, t.min, t.sec, t.wday, t.yday`,
		`local t = {year = 2000, month = 3, day = 0, hour = -1, min = -1, sec = -1}
			os.time(t)
			return t.year, t.month, t.day, t.hour, t.min, t.sec, t.wday, t.yday`,
		`local noon = os.time({year = 2000, month = 1, day = 1})
			return noon == os.time({year = 2000, month = 1, day = 1, hour = 12}),
				os.time({year = 2000, month = 1, day = 1, hour = 12, min = 30, sec = 15}) - noon,
				os.time({year = "2000", month = "1", day = "1"}) == noon`,
		`return pcall(os.time, {})`,
		`return pcall(os.time, {year = 2000})`,
		`return pcall(os.time, {year = 2000, month = 1})`,
		`return pcall(os.time, {year = 2000, month = 1, day = "x"})`,
		`return pcall(os.time, {year = 2000, month = 1, day = 1.5})`,
		`return pcall(os.time, 5)`,
		`return pcall(os.time, {year = 2^40, month = 1, day = 1})`,
		`return pcall(os.time, {year = 2000, month = 1, day = 2^31})`,
		// a year apart, so that the result is the same in every time zone.
		`local ok, late = pcall(os.time, {year = 2000, month = 2^31, day = 1})
			return ok, late - os.time({year = 2000, month = 2^31 - 12, day = 1})`,
		`return pcall(os.time, {year = -2^31, month = 1, day = 1})`,
		`return math.type(os.time()), os.time() > 1.7e9, os.time() - os.time(os.date("*t")) <= 1`,
		`return os.difftime(10, 4), math.type(os.difftime(10, 4)), os.difftime(4, 10), os.difftime("10", 4),
			pcall(os.difftime, 1), pcall(os.difftime, "a", 1), pcall(os.difftime)`,
		`return type(os.clock()), os.clock() >= 0, math.type(os.clock())`,
		`return os.getenv("NO_SUCH_VARIABLE_XYZ"), pcall(os.getenv), pcall(os.getenv, {}), type(os.getenv("PATH"))`,
		`return os.setlocale(), os.setlocale("C"), os.setlocale(nil, "all"), os.setlocale("xx_YY"),
			os.setlocale("C", "numeric"), os.setlocale(nil, "collate"), os.setlocale("POSIX", "time") ~= nil,
			pcall(os.setlocale, "C", "bad"), pcall(os.setlocale, {})`,
		`local name = os.tmpname()
			local removed, again, message, number = os.remove(name), os.remove(name)
			return type(name), removed, again, message:gsub(name, "NAME", 1, true), number`,
		`local name = os.tmpname()
			local moved = os.rename(name, name .. ".moved")
			local missing, message, number = os.rename(name, name .. ".other")
			return moved, missing, message:gsub(name, "NAME", 1, true), number, os.remove(name .. ".moved"),
				pcall(os.remove), pcall(os.rename, "a")`,
		`return os.execute(), os.execute("exit 3")`,
		`return os.execute("true")`,
		`return os.execute("kill -9 $$")`,
		`return pcall(os.execute, {})`,
		`return pcall(os.exit, "x")`,
		`return pcall(os.exit, {})`,
		`local names = {}
			for key in pairs(os) do names[#names + 1] = key end
			table.sort(names)
			return table.concat(names, " ")`,
	}
}
