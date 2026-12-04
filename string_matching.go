package lua

import "strings"

// newMatcher gives a matcher the budget the running call has left. matchers are reused: one is
// taken for each matching call in progress, and matching calls nest only through a gsub callback.
func (call CallContext) newMatcher(source, pattern string) *patternMatcher {
	state := call.thread.State
	var matcher *patternMatcher
	if last := len(state.libraries.matchers) - 1; last >= 0 {
		matcher, state.libraries.matchers = state.libraries.matchers[last], state.libraries.matchers[:last]
	} else {
		matcher = new(patternMatcher)
	}
	// the captures need no clearing: only those below level are ever read.
	matcher.source, matcher.pattern, matcher.level, matcher.steps = source, pattern, 0, 0
	matcher.limit = call.thread.remaining * stepsPerUnit
	return matcher
}

// endMatching is deferred by every function that runs a matcher. it charges the steps taken to
// the instruction budget, returns the matcher for reuse, and turns what the matcher raised into
// the function's error. it takes the results by address so that no closure is allocated.
func (call CallContext) endMatching(matcher *patternMatcher, count *int, err *error) {
	thread := call.thread
	thread.remaining -= min(thread.remaining, matcher.steps/stepsPerUnit)
	matcher.source, matcher.pattern = "", ""
	thread.libraries.matchers = append(thread.libraries.matchers, matcher)
	if recovered := recover(); recovered != nil {
		failure, expected := recovered.(*patternFailure)
		if !expected {
			panic(recovered)
		}
		*count, *err = 0, thread.raiseText(failure.message)
		if failure.exceeded {
			thread.remaining, *err = 0, ErrInstructionLimit
		}
	}
}

// captureValue is one capture as a lua value: a string, or a position for "()".
func (call CallContext) captureValue(matcher *patternMatcher, index, start, end int) (Value, error) {
	text, position, isPosition := matcher.capture(index, start, end)
	if isPosition {
		return Integer(position), nil
	}
	return call.thread.State.String(text)
}

// returnCaptures writes a match's captures as results from first on; a pattern without captures
// yields the whole match when whole is set.
func (call CallContext) returnCaptures(matcher *patternMatcher, first, start, end int, whole bool) (int, error) {
	count := matcher.level
	if count == 0 && whole {
		count = 1
	}
	for index := range count {
		value, err := call.captureValue(matcher, index, start, end)
		if err != nil {
			return 0, err
		}
		if err := call.SetResult(first+index, value); err != nil {
			return 0, err
		}
	}
	return first + count, nil
}

func (call CallContext) findArguments() (source, pattern string, start int, err error) {
	if source, err = call.stringArgument(0); err != nil {
		return
	}
	if pattern, err = call.stringArgument(1); err != nil {
		return
	}
	initial, err := call.optionalInteger(2, 1)
	return source, pattern, int(startPosition(initial, len(source))) - 1, err
}

func (call CallContext) find(find bool) (count int, err error) {
	source, pattern, start, err := call.findArguments()
	if err != nil {
		return 0, err
	}
	if start > len(source) {
		return call.setResults(Nil())
	}
	if find && (call.Argument(3).Truth() || plainPattern(pattern)) {
		if err := call.thread.spend(len(source) - start); err != nil {
			return 0, err
		}
		found := strings.Index(source[start:], pattern)
		if found < 0 {
			return call.setResults(Nil())
		}
		return call.setResults(Integer(int64(start+found+1)), Integer(int64(start+found+len(pattern))))
	}
	anchored := strings.HasPrefix(pattern, "^")
	if anchored {
		pattern = pattern[1:]
	}
	matcher := call.newMatcher(source, pattern)
	defer call.endMatching(matcher, &count, &err)
	for ; start <= len(source); start++ {
		matcher.reset()
		if end := matcher.match(start, 0); end >= 0 {
			if !find {
				return call.returnCaptures(matcher, 0, start, end, true)
			}
			if _, err := call.setResults(Integer(int64(start+1)), Integer(int64(end))); err != nil {
				return 0, err
			}
			return call.returnCaptures(matcher, 2, start, end, false)
		}
		if anchored {
			break
		}
	}
	return call.setResults(Nil())
}

func stringFind(call CallContext) (int, error)  { return call.find(true) }
func stringMatch(call CallContext) (int, error) { return call.find(false) }

// gmatch returns a new function for every call. the iteration state lives in the go closure,
// which holds go strings and so nothing the collector needs to trace.
func stringGlobalMatch(call CallContext) (int, error) {
	source, pattern, start, err := call.findArguments()
	if err != nil {
		return 0, err
	}
	if start > len(source) {
		start = len(source) + 1
	}
	lastMatch := -1
	iterator, err := call.thread.State.NewHostFunction(func(call CallContext) (count int, err error) {
		matcher := call.newMatcher(source, pattern)
		defer call.endMatching(matcher, &count, &err)
		for ; start <= len(source); start++ {
			matcher.reset()
			if end := matcher.match(start, 0); end >= 0 && end != lastMatch {
				from := start
				start, lastMatch = end, end
				return call.returnCaptures(matcher, 0, from, end, true)
			}
		}
		return 0, nil
	})
	if err != nil {
		return 0, err
	}
	return call.setResults(iterator)
}

func stringSubstitute(call CallContext) (count int, err error) {
	source, err := call.stringArgument(0)
	if err != nil {
		return 0, err
	}
	pattern, err := call.stringArgument(1)
	if err != nil {
		return 0, err
	}
	replacement := call.Argument(2)
	switch replacement.Kind() {
	case StringKind, IntegerKind, FloatKind, TableKind, FunctionKind:
	default:
		return 0, call.typeMismatch(2, "string/function/table")
	}
	limit, err := call.optionalInteger(3, int64(len(source))+1)
	if err != nil {
		return 0, err
	}
	anchored := strings.HasPrefix(pattern, "^")
	if anchored {
		pattern = pattern[1:]
	}
	matcher := call.newMatcher(source, pattern)
	defer call.endMatching(matcher, &count, &err)
	var storage [256]byte
	result := storage[:0]
	position, lastMatch, matches, changed := 0, -1, int64(0), false
	for matches < limit {
		matcher.reset()
		if end := matcher.match(position, 0); end >= 0 && end != lastMatch {
			matches++
			var replaced bool
			if result, replaced, err = call.replacement(matcher, result, replacement, position, end); err != nil {
				return 0, err
			}
			changed = changed || replaced
			position, lastMatch = end, end
		} else if position < len(source) {
			result = append(result, source[position])
			position++
		} else {
			break
		}
		if anchored {
			break
		}
		if len(result) > maximumStringBytes {
			return 0, errNotEnoughMemory
		}
	}
	if !changed {
		return call.setResults(call.argument(0), Integer(matches))
	}
	result = append(result, source[position:]...)
	if _, err := call.returnBytes(result); err != nil {
		return 0, err
	}
	return 2, call.SetResult(1, Integer(matches))
}

// replacement appends what one match is replaced by and reports whether that differs from
// keeping the match: a false or nil result from a table or function keeps it.
func (call CallContext) replacement(matcher *patternMatcher, result []byte, replacement Value,
	start, end int) ([]byte, bool, error) {
	thread := call.thread
	var value Value
	switch replacement.Kind() {
	case FunctionKind:
		var storage [4]Value
		arguments := storage[:0]
		for index := range max(matcher.level, 1) {
			captured, err := call.captureValue(matcher, index, start, end)
			if err != nil {
				return result, false, err
			}
			arguments = append(arguments, captured)
		}
		var destination [1]Value
		results, err := call.Call(replacement, arguments, destination[:0])
		if err != nil {
			return result, false, err
		}
		if len(results) != 0 {
			value = results[0]
		}
	case TableKind:
		key, err := call.captureValue(matcher, 0, start, end)
		if err != nil {
			return result, false, err
		}
		if value, err = call.index(replacement, key); err != nil {
			return result, false, err
		}
	default:
		template, _ := thread.stringOrNumber(replacement)
		for {
			escape := strings.IndexByte(template, '%')
			if escape < 0 {
				break
			}
			result = append(result, template[:escape]...)
			switch selector := at(template, escape+1); {
			case selector == '%':
				result = append(result, '%')
			case selector == '0':
				result = append(result, matcher.source[start:end]...)
			case selector >= '1' && selector <= '9':
				text, position, isPosition := matcher.capture(int(selector-'1'), start, end)
				if isPosition {
					text, _ = numberText(Integer(position))
				}
				result = append(result, text...)
			default:
				matcher.fail("invalid use of '%' in replacement string")
			}
			template = template[min(escape+2, len(template)):]
		}
		return append(result, template...), true, nil
	}
	if !value.Truth() {
		return append(result, matcher.source[start:end]...), false, nil
	}
	text, valid := thread.stringOrNumber(value)
	if !valid {
		matcher.fail("invalid replacement value (a " + typeName(value) + ")")
	}
	return append(result, text...), true, nil
}
