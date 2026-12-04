package lua

import (
	"errors"
	"strings"
)

func baseHandledCall(call CallContext) (int, error) {
	if call.argumentCount < 2 || call.Argument(1).Kind() != FunctionKind {
		return 0, call.ArgumentError(1, "function expected, got "+suppliedType(call, 1))
	}
	// the handler stays in the frame's second slot: the callee's results are delivered there
	// only when it returns, and a failure reads the handler before overwriting it.
	thread := call.thread
	thread.frames[len(thread.frames)-1].continuation = continuationHandledWaiting
	if err := thread.protect(); err != nil {
		return 0, err
	}
	if err := thread.enter(call.Argument(0), nil, call.base+2, call.argumentCount-2,
		call.base+1, -1, false); err != nil {
		return 0, err
	}
	return 0, errContinueCall
}

func suppliedType(call CallContext, index int) string {
	if index >= call.argumentCount {
		return "no value"
	}
	return call.Argument(index).TypeName()
}

// chunkDisplayName follows C Lua: "=name" and "@file" name themselves, and anything else is
// source text, shown as its first line cut to fit.
func chunkDisplayName(name string) string {
	const limit = 60
	// a chunk name is a C string there: it ends at a zero byte.
	name, _, _ = strings.Cut(name, "\x00")
	if strings.HasPrefix(name, "=") {
		return name[1:min(len(name), limit)]
	}
	if strings.HasPrefix(name, "@") {
		if len(name) <= limit {
			return name[1:]
		}
		return "..." + name[len(name)-(limit-4):]
	}
	const available = limit - len(`[string "..."]`) - 1
	line, _, cut := strings.Cut(name, "\n")
	if !cut && len(line) < available {
		return `[string "` + line + `"]`
	}
	return `[string "` + line[:min(len(line), available)] + `..."]`
}

func baseLoad(call CallContext) (int, error) {
	thread, chunk := call.thread, call.Argument(0)
	fail := func(message string) (int, error) {
		text, err := thread.State.String(message)
		if err != nil {
			return 0, err
		}
		return call.setResults(Nil(), text)
	}
	var source strings.Builder
	name := "=(load)"
	switch chunk.Kind() {
	case StringKind, IntegerKind, FloatKind:
		name, _ = thread.stringOrNumber(chunk)
		source.WriteString(name)
	case FunctionKind:
		for {
			pieces, err := call.Call(chunk, nil, nil)
			if err != nil {
				// a failing reader fails the load; its error value is the message.
				var failure *Error
				if executionInterrupted(err) || !errors.As(err, &failure) {
					return 0, err
				}
				defer failure.Close()
				value, err := failure.Value()
				if err != nil {
					return 0, err
				}
				return call.setResults(Nil(), value)
			}
			if len(pieces) == 0 || pieces[0].Kind() == NilKind {
				break
			}
			piece, text := thread.stringOrNumber(pieces[0])
			if !text {
				return fail("reader function must return a string")
			}
			if piece == "" {
				break
			}
			if source.Len()+len(piece) > maximumLoadedSource {
				return fail("chunk exceeds the source size limit")
			}
			source.WriteString(piece)
		}
	default:
		return 0, call.ArgumentError(0, "function expected, got "+suppliedType(call, 0))
	}
	name, err := call.OptionalString(1, name)
	if err != nil {
		return 0, err
	}
	mode, err := call.OptionalString(2, "bt")
	if err != nil {
		return 0, err
	}
	if !strings.Contains(mode, "t") {
		return fail("attempt to load a text chunk (mode is '" + mode + "')")
	}
	// compiling is work the instruction budget would not otherwise see.
	if cost := uint64(source.Len()); cost >= thread.remaining {
		return 0, ErrInstructionLimit
	} else {
		thread.remaining -= cost
	}
	program, err := compileChunk(chunkDisplayName(name), name, source.String())
	if err != nil {
		return fail(scriptMessage(err))
	}
	environment := call.Captured(0)
	if call.argumentCount >= 4 {
		environment = call.Argument(3)
	}
	// the code is charged when its first function is created; make room for it here, where a
	// collection is safe.
	if err := thread.reserveForHost(codeFootprint(program.code)); err != nil {
		return 0, err
	}
	loaded, err := thread.State.load(program, environment)
	if err != nil {
		if errors.Is(err, ErrMemoryLimit) {
			return 0, err
		}
		return fail(err.Error())
	}
	defer loaded.Close()
	function, err := loaded.Function(0)
	if err != nil {
		return fail(err.Error())
	}
	return call.setResults(thread.hold(function))
}

// maximumLoadedSource matches the compiler's own limit on one source input.
const maximumLoadedSource = 1 << 20
