package main

import (
	"fmt"
	"os"

	"github.com/magisterai/lua"
)

// compileOnly is --parse and --list: every file named is compiled, and listed if that was
// asked, and nothing runs.
func (session *session) compileOnly() int {
	script := session.options.script
	if script < 1 {
		session.report("no script to compile")
		return 1
	}
	for _, name := range session.arguments[script:] {
		contents, err := os.ReadFile(name)
		if err != nil {
			session.report("cannot open " + name + reasonOf(err))
			return 1
		}
		program, err := lua.Compile(name, withoutFirstLine(string(contents)))
		if err != nil {
			session.report(describe(err))
			return 1
		}
		if session.options.listing {
			fmt.Fprint(session.output, program.Listing())
		}
	}
	return 0
}
