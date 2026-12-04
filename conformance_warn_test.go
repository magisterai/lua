package lua

func init() {
	// what a warning writes goes to the host; these are the parts a script can see.
	conformanceSources["warn"] = []string{
		`return select("#", warn("@off")), select("#", warn("@bogus")), select("#", warn("@on", "x")), type(warn)`,
		`return pcall(warn)`, `return pcall(warn, nil)`, `return pcall(warn, "a", {})`, `return pcall(warn, "a", nil, "c")`,
		`return pcall(warn, 1, 2.5)`, `return pcall(warn, "@unknown")`, `return pcall(warn, true)`,
		`return pcall(warn, "a", "b", "c", print)`,
	}
}
