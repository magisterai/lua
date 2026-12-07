package main

import (
	"fmt"
	"strings"

	"github.com/magisterai/lua"
)

const (
	defaultPrompt             = "> "
	defaultContinuationPrompt = ">> "
)

// interact is the reference's read-eval-print loop: a line is run as an expression whose values
// are printed, or else as a statement, which goes on over more lines while it is incomplete.
// errors here are shown without the program's name.
func (session *session) interact() error {
	programName := session.options.programName
	session.options.programName = ""
	defer func() { session.options.programName = programName }()
	session.warnOfLineEditor()
	for {
		mark := session.call.Mark()
		function, message, more, err := session.readStatement()
		if err != nil {
			return err
		}
		if !more {
			break
		}
		if function.Kind() == lua.NilKind {
			session.report(message)
		} else if err := session.evaluate(function); err != nil {
			return err
		}
		session.call.Release(mark)
	}
	fmt.Fprintln(session.output)
	return nil
}

// warnOfLineEditor says that the library named for editing lines cannot be loaded. this
// command has no line editor and loads none, so the warning is true of any library named.
func (session *session) warnOfLineEditor() {
	if name, set := session.variable("LUA_READLINELIB"); set {
		_ = session.warning("unable to load readline library '" + name + "'")
	}
}

func (session *session) warning(text string) error {
	message, err := session.state.String(text)
	if err != nil {
		return err
	}
	_, err = session.call.Call(session.warn, []lua.Value{message}, nil)
	return err
}

func (session *session) evaluate(function lua.Value) error {
	results, message, failed, err := session.protected(function)
	if err != nil {
		return err
	}
	if failed {
		session.report(message)
		return nil
	}
	if len(results) == 0 {
		return nil
	}
	printer, err := session.global("print")
	if err != nil {
		return err
	}
	message, failed, err = attempt(session.call, session.attempt, printer, results)
	if failed {
		session.report("error calling 'print' (" + message + ")")
	}
	return err
}

// attempt calls a function under pcall, with no message handler. message is the error it
// raised, as the reference prints an error value: text, or "(null)" for one that is not.
func attempt(call lua.CallContext, protect, function lua.Value, arguments []lua.Value) (message string, failed bool,
	err error) {
	results, err := call.Call(protect, append([]lua.Value{function}, arguments...), nil)
	if err != nil || len(results) != 0 && results[0].Truth() {
		return "", false, err
	}
	message = "(null)"
	if len(results) > 1 {
		if text, isText := call.State().ToText(results[1]); isText {
			message = text
		}
	}
	return message, true, nil
}

// readStatement reads lines until they make a chunk or cannot. more is false when there is no
// more input.
func (session *session) readStatement() (function lua.Value, message string, more bool, err error) {
	text, read, err := session.readLine(true)
	if err != nil || !read {
		return lua.Nil(), "", false, err
	}
	if function, _, err = session.loadText("return "+text+";", "=stdin", "t"); err != nil {
		return lua.Nil(), "", false, err
	}
	if function.Kind() != lua.NilKind {
		return function, "", true, nil
	}
	session.warnOfLocal(text)
	for {
		if function, message, err = session.loadText(text, "=stdin", "t"); err != nil {
			return lua.Nil(), "", false, err
		}
		// a chunk that ends too soon says so at the end of its message.
		if function.Kind() != lua.NilKind || !strings.HasSuffix(message, "<eof>") {
			return function, message, true, nil
		}
		next, read, err := session.readLine(false)
		if err != nil {
			return lua.Nil(), "", false, err
		}
		if !read {
			return lua.Nil(), message, true, nil
		}
		text += "\n" + next
	}
}

func (session *session) warnOfLocal(line string) {
	rest, declared := strings.CutPrefix(strings.TrimLeft(line, " \t"), "local")
	if declared && (rest == "" || strings.ContainsAny(rest[:1], " \t")) {
		fmt.Fprintln(session.errors, "warning: locals do not survive across lines in interactive mode")
	}
}

// readLine shows a prompt and reads a line, without its end. the prompt is the global _PROMPT,
// or _PROMPT2 for a line that continues a statement, as tostring writes it.
func (session *session) readLine(first bool) (line string, read bool, err error) {
	name, prompt := "_PROMPT", defaultPrompt
	if !first {
		name, prompt = "_PROMPT2", defaultContinuationPrompt
	}
	value, err := session.global(name)
	if err != nil {
		return "", false, err
	}
	if value.Kind() != lua.NilKind {
		if prompt, err = session.call.ToString(value); err != nil {
			return "", false, err
		}
	}
	fmt.Fprint(session.output, prompt)
	_ = session.output.Flush()
	line, readErr := session.input.ReadString('\n')
	if readErr != nil && line == "" {
		if session.limit.Err() != nil {
			// the wait for a line ended with the time the run was given.
			return "", false, readErr
		}
		return "", false, nil
	}
	return strings.TrimSuffix(line, "\n"), true, nil
}
