package lua

func init() {
	message := func(body string) string {
		return `local t = {} return select(2, pcall(function() ` + body + ` end))`
	}
	conformanceSources["constant expressions"] = []string{
		`return 1 + 2, 7 // 2, 7.0 // 2, 2 ^ 10, 1 / 4, 7 % -3, -7 % 3, 5.5 % -2, 3 | 4, 3 ~ 5, ~0, 3 & 2.0`,
		`return 1 << 63, 1 << 64, -1 >> 1, 1 << -1, 2 >> -62, -1 >> 64, 1 << 62 << 1, 3.0 << 1`,
		`return 9223372036854775807 + 1, -9223372036854775807 - 2, 9223372036854775807 * 2,
			(-9223372036854775807 - 1) // -1, (-9223372036854775807 - 1) % -1, -(-9223372036854775807 - 1)`,
		`return 9007199254740993 + 0.0, 2 ^ 53 | 0, 1e308 * 10, -1e308 * 10, 2 ^ 0.5, 2 ^ -1, 10 // 0.3, -10 % 0.3`,
		`return 1 / (0.0 * -1), 1 / -0.0, 1 / (3 - 3.0), 1 / (0 * -1), 1 / -(0.0), 0 / 0 ~= 0 / 0, 1 // 0.0, -1 % 0.0 ~= 0`,
		`return not nil, not 0, not "", not false, not not nil, (not 1) == false, not (1 + 1), not {} == false`,
		`return 2 ^ 3 ^ 2, -2 ^ 2, (2 + 3) * 4, 10 - 2 - 3, "10" + 1, 10 .. 20, 2 * 3 .. 4, - - 3, - ~ 3, ~ - 3`,
		`local t = {[1 + 1] = "two", [2 * 3] = "six", [2 ^ 1] = "float two", [-1] = "minus", 5 - 4}
			return t[2], t[6], t[-1], t[1], #t`,
		`local count = 0
			if 1 + 1 then count = count + 1 end
			if not (2 * 0) then count = count + 10 end
			while not 1 do count = count + 100 end
			repeat count = count + 1000 until 1 - 1
			return count, 2 * 3 == 6, 6 == 2 * 3, 1 + 1 < 3, 2 ^ 2 == 4, 1 + 1 == 2.0`,
		`local function three() return 1 + 2, 2 * 3 end
			local a, b, c = three()
			local d <const> = 4 * 5
			return a, b, c, d, (1 + 1), #{1 + 1, 2 + 2}, select("#", 1 + 1, nil)`,
		message(`return t[1 + 1].x`), message(`return t[2 ^ 1].x`), message(`return t[-1].x`),
		message(`return t[(3 * 4) // 5].x`), message(`return t[1 // 0].x`), message(`return (1 + 2)()`),
		message(`return #(1 + 2)`), message(`return (2 * 3).x`), message(`return 1 << 2.5`),
		message(`return 5 % 0`), message(`return 2 ^ 53 << 1.5`), message(`return ("a" + 1)`),
		message(`return -{}`), message(`return ~1.5`), message(`return 1 < "x" + 1`),
		// an integer key has a name in a message when it is one the reference has an instruction for.
		message(`return t[255].x`), message(`return t[256].x`), message(`return t[0].x`),
		message(`return t[200 + 55].x`), message(`return t[255 + 1].x`), message(`return t[1.0].x`),
		message(`t[300].x = 1`), message(`return t[3]()`), message(`return t[300]()`), message(`return t[-3]()`),
		`local lines = ""
			debug.sethook(function(_, line) lines = lines .. line .. " " end, "l")
			local x = 1 +
				2
			local y = x +
				3 *
				4
			local z = {
				1 + 1,
				2 *
				2,
			}
			debug.sethook()
			return lines, x, y, z[2]`,
	}
}
