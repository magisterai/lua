package lua

import "strings"

// newMatcher gives a matcher the budget the running call has left.
func (call CallContext) newMatcher(source, pattern string) *patternMatcher {
	return &patternMatcher{source: source, pattern: pattern, limit: call.thread.remaining * stepsPerUnit}
}

// guarded runs matching code and turns what the matcher raises into the error to return, after
// charging the steps taken to the instruction budget.
func (call CallContext) guarded(matcher *patternMatcher, run func() (int, error)) (count int, err error) {
	defer func() {
		thread := call.thread
		thread.remaining -= min(thread.remaining, matcher.steps/stepsPerUnit)
		matcher.steps %= stepsPerUnit
		if recovered := recover(); recovered != nil {
			failure, expected := recovered.(*patternFailure)
			if !expected {
				panic(recovered)
			}
			count, err = 0, thread.raiseText(failure.message)
			if failure.exceeded {
				thread.remaining, err = 0, ErrInstructionLimit
			}
		}
	}()
	return run()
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

func (call CallContext) find(find bool) (int, error) {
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
	return call.guarded(matcher, func() (int, error) {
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
	})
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
	iterator, err := call.thread.State.NewHostFunction(func(call CallContext) (int, error) {
		matcher := call.newMatcher(source, pattern)
		return call.guarded(matcher, func() (int, error) {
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
	})
	if err != nil {
		return 0, err
	}
	return call.setResults(iterator)
}

func stringSubstitute(call CallContext) (int, error) {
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
	var result strings.Builder
	return call.guarded(matcher, func() (int, error) {
		position, lastMatch, count, changed := 0, -1, int64(0), false
		for count < limit {
			matcher.reset()
			if end := matcher.match(position, 0); end >= 0 && end != lastMatch {
				count++
				replaced, err := call.replacement(matcher, &result, replacement, position, end)
				if err != nil {
					return 0, err
				}
				changed = changed || replaced
				position, lastMatch = end, end
			} else if position < len(source) {
				result.WriteByte(source[position])
				position++
			} else {
				break
			}
			if anchored {
				break
			}
			if result.Len() > maximumStringBytes {
				return 0, errNotEnoughMemory
			}
		}
		if !changed {
			return call.setResults(call.Argument(0), Integer(count))
		}
		result.WriteString(source[position:])
		if err := call.thread.spend(result.Len()); err != nil {
			return 0, err
		}
		text, err := call.thread.State.String(result.String())
		if err != nil {
			return 0, err
		}
		return call.setResults(text, Integer(count))
	})
}

// replacement appends what one match is replaced by and reports whether that differs from
// keeping the match: a false or nil result from a table or function keeps it.
func (call CallContext) replacement(matcher *patternMatcher, result *strings.Builder, replacement Value,
	start, end int) (bool, error) {
	thread := call.thread
	var value Value
	switch replacement.Kind() {
	case FunctionKind:
		count := max(matcher.level, 1)
		arguments := make([]Value, count)
		for index := range arguments {
			var err error
			if arguments[index], err = call.captureValue(matcher, index, start, end); err != nil {
				return false, err
			}
		}
		results, err := call.Call(replacement, arguments, nil)
		if err != nil {
			return false, err
		}
		if len(results) != 0 {
			value = results[0]
		}
	case TableKind:
		key, err := call.captureValue(matcher, 0, start, end)
		if err != nil {
			return false, err
		}
		if value, err = call.index(replacement, key); err != nil {
			return false, err
		}
	default:
		template, _ := thread.stringOrNumber(replacement)
		for {
			escape := strings.IndexByte(template, '%')
			if escape < 0 {
				break
			}
			result.WriteString(template[:escape])
			switch selector := at(template, escape+1); {
			case selector == '%':
				result.WriteByte('%')
			case selector == '0':
				result.WriteString(matcher.source[start:end])
			case selector >= '1' && selector <= '9':
				text, position, isPosition := matcher.capture(int(selector-'1'), start, end)
				if isPosition {
					text, _ = numberText(Integer(position))
				}
				result.WriteString(text)
			default:
				matcher.fail("invalid use of '%' in replacement string")
			}
			template = template[min(escape+2, len(template)):]
		}
		result.WriteString(template)
		return true, nil
	}
	if !value.Truth() {
		result.WriteString(matcher.source[start:end])
		return false, nil
	}
	text, valid := thread.stringOrNumber(value)
	if !valid {
		matcher.fail("invalid replacement value (a " + typeName(value) + ")")
	}
	result.WriteString(text)
	return true, nil
}
