package lua

import "strings"

// warnings is the state of warn. messages reach the host only through the handler it sets;
// nothing is written anywhere by default.
type warnings struct {
	handler func(message string)
	on      bool
}

// SetWarningHandler chooses who receives the messages of warn, each complete and without a line
// end, and the warning the runtime itself gives of an error in a finalizer, which is
// "error in __gc (the message)" as in C Lua. Setting a handler turns warnings on, and nil turns
// them off. A script can turn them off and on again with warn("@off") and warn("@on"). The
// handler runs inside the call that warned and must not use the state.
func (state *State) SetWarningHandler(handler func(message string)) {
	state.libraries.warnings = warnings{handler: handler, on: handler != nil}
}

// warn gives the handler a message of the runtime's own, when warnings are on.
func (state *State) warn(message string) {
	if warnings := &state.libraries.warnings; warnings.on && warnings.handler != nil {
		warnings.handler(message)
	}
}

func baseWarn(call CallContext) (int, error) {
	thread := call.thread
	if _, err := call.StringArgument(0); err != nil {
		return 0, err
	}
	total := 0
	for index := 0; index < call.argumentCount; index++ {
		piece, err := call.StringArgument(index)
		if err != nil {
			return 0, err
		}
		total += len(piece)
	}
	first, _ := thread.stringOrNumber(call.Argument(0))
	if call.argumentCount == 1 && strings.HasPrefix(first, "@") {
		// a control message. unknown ones are ignored.
		switch first {
		case "@on":
			thread.libraries.warnings.on = true
		case "@off":
			thread.libraries.warnings.on = false
		}
		return 0, nil
	}
	if !thread.libraries.warnings.on || thread.libraries.warnings.handler == nil {
		return 0, nil
	}
	if total > MaximumStringBytes {
		return 0, ErrTooLarge
	}
	// the message is the host's memory, but a script must not be able to make it without limit.
	if err := thread.reserveForHost(total); err != nil {
		return 0, err
	}
	if err := thread.spend(total); err != nil {
		return 0, err
	}
	var message strings.Builder
	message.Grow(total)
	for index := 0; index < call.argumentCount; index++ {
		piece, _ := thread.stringOrNumber(call.Argument(index))
		message.WriteString(piece)
	}
	thread.libraries.warnings.handler(message.String())
	return 0, nil
}
