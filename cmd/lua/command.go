// Command lua runs Lua 5.5 scripts as the interpreter of C Lua does: the same options, the
// same messages and the same prompt. It adds options that bound a script by time, by
// instructions and by memory, and that choose the libraries the script is given.
package main

import "os"

func main() {
	status := run(os.Args)
	os.Exit(status)
}
