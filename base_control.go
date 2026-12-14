package lua

import (
	"errors"
	"strings"

	"github.com/magisterai/lua/internal/bytecode"
)

func baseHandledCall(call CallContext) (int, error) {
	if call.argumentCount < 2 || call.Argument(1).Kind() != FunctionKind {
		return 0, call.ArgumentError(1, "function expected, got "+call.argumentTypeName(1))
	}
	// the handler stays in the frame's second slot, where an error raised under this call finds
	// it. the callee's results are delivered there only when it returns.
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
		return 0, call.ArgumentError(0, "function expected, got "+call.argumentTypeName(0))
	}
	name, err := call.OptionalString(1, name)
	if err != nil {
		return 0, err
	}
	mode, err := call.OptionalString(2, "bt")
	if err != nil {
		return 0, err
	}
	if strings.Contains(mode, "B") {
		// a mode of the reference's C interface, which lua code may not ask for.
		return 0, call.ArgumentError(2, "invalid mode")
	}
	environment := call.Captured(0)
	if call.argumentCount >= 4 {
		environment = call.Argument(3)
	}
	function, failure, err := call.loadChunk(source.String(), name, mode, environment)
	if err != nil {
		return 0, err
	}
	if failure != "" {
		return fail(failure)
	}
	return call.setResults(function)
}

// loadChunk makes a function of source text or of a binary chunk, with environment as its first
// upvalue. failure is the message for a chunk that cannot be loaded, which load returns and
// require raises; err is what stops the call.
func (call CallContext) loadChunk(source, name, mode string, environment Value) (function Value, failure string,
	err error) {
	thread := call.thread
	if len(source) > maximumLoadedSource {
		return Nil(), "chunk exceeds the source size limit", nil
	}
	// a binary chunk begins with a byte no source text begins with, as in the reference.
	binary, kind := strings.HasPrefix(source, bytecode.Signature[:1]), "text"
	if binary {
		kind = "binary"
	}
	if !strings.Contains(mode, kind[:1]) {
		return Nil(), "attempt to load a " + kind + " chunk (mode is '" + mode + "')", nil
	}
	// compiling is work the instruction budget would not otherwise see.
	if cost := uint64(len(source)); cost >= thread.remaining {
		if err := thread.spendSlowly(cost); err != nil {
			return Nil(), "", err
		}
	} else {
		thread.remaining -= cost
	}
	var program *Program
	if binary {
		if program, err = Undump([]byte(source)); err != nil {
			// the reference names a binary chunk that has no name of its own this way.
			described := "binary string"
			if strings.HasPrefix(name, "@") || strings.HasPrefix(name, "=") {
				described = name[1:]
			} else if !strings.HasPrefix(name, bytecode.Signature[:1]) {
				described = name
			}
			return Nil(), described + ": " + err.Error(), nil
		}
	} else if program, err = compileChunk(chunkDisplayName(name), name, source); err != nil {
		return Nil(), scriptMessage(err), nil
	}
	// the code is charged when its first function is created; make room for it here, where a
	// collection is safe.
	if err := thread.reserveForHost(codeFootprint(program.code)); err != nil {
		return Nil(), "", err
	}
	loaded, err := thread.State.load(program, environment)
	if err != nil {
		if errors.Is(err, ErrMemoryLimit) {
			return Nil(), "", err
		}
		return Nil(), err.Error(), nil
	}
	defer loaded.Close()
	if function, err = loaded.Function(0); err != nil {
		return Nil(), err.Error(), nil
	}
	return thread.hold(function), "", nil
}

// maximumLoadedSource is the most a script may load as one chunk, through load, loadfile, dofile
// or require. a host compiles as much as it chooses to; a script does not choose for it.
const maximumLoadedSource = 1 << 20
