package main

import (
	"fmt"

	"github.com/magisterai/lua"
)

// addDebugger gives the debug library its function debug, which the runtime leaves out because
// it reads the keyboard: it runs each line that is typed until one says "cont". the command
// supplies it as the reference's interpreter has it.
func (session *session) addDebugger(globals, load, protect lua.Value) error {
	debugging, err := session.field(globals, "debug")
	if err != nil || debugging.Kind() != lua.TableKind {
		return err
	}
	function, err := session.state.NewHostFunction(session.debug, globals, load, protect)
	if err != nil {
		return err
	}
	return session.setField(debugging, "debug", function)
}

func (session *session) debug(call lua.CallContext) (int, error) {
	state := call.State()
	name, err := state.String("=(debug command)")
	if err != nil {
		return 0, err
	}
	for {
		_ = session.output.Flush()
		fmt.Fprint(session.errors, "lua_debug> ")
		line, readErr := session.input.ReadString('\n')
		if readErr != nil && line == "" || line == "cont\n" {
			return 0, nil
		}
		mark := call.Mark()
		text, err := state.String(line)
		if err != nil {
			return 0, err
		}
		results, err := call.Call(call.Captured(1), []lua.Value{text, name, lua.Nil(), call.Captured(0)}, nil)
		if err != nil {
			return 0, err
		}
		if len(results) != 0 && results[0].Kind() != lua.NilKind {
			message, failed, err := attempt(call, call.Captured(2), results[0], nil)
			if err != nil {
				return 0, err
			}
			if failed {
				fmt.Fprintln(session.errors, message)
			}
		} else if len(results) > 1 {
			message, _ := state.ToText(results[1])
			fmt.Fprintln(session.errors, message)
		}
		call.Release(mark)
	}
}
