package library

import (
	"errors"
	"strconv"
	"strings"

	"github.com/magisterai/lua"
)

// matchers are the pattern matchers of one opened string library. they are reused: one is taken
// for each matching call in progress, and matching calls nest only through a gsub callback.
type matchers struct{ free []*patternMatcher }

// take gives a matcher the call it works for, whose budget pays for its steps.
func (pool *matchers) take(call lua.CallContext, source, pattern string) *patternMatcher {
	var matcher *patternMatcher
	if last := len(pool.free) - 1; last >= 0 {
		matcher, pool.free = pool.free[last], pool.free[:last]
	} else {
		matcher = new(patternMatcher)
	}
	// the captures need no clearing: only those below level are ever read.
	matcher.source, matcher.pattern, matcher.level, matcher.steps = source, pattern, 0, 0
	matcher.call = call
	matcher.lead, matcher.seeks = leadingLiteral(pattern)
	matcher.limit = matcher.allowance()
	return matcher
}

// end is deferred by every function that runs a matcher. it charges the steps not yet charged
// to the instruction budget, returns the matcher for reuse, and turns what the matcher raised
// into the function's error. it takes the results by address so that no closure is allocated.
func (pool *matchers) end(call lua.CallContext, matcher *patternMatcher, count *int, err *error) {
	// a matcher that used the whole budget leaves none, and the instruction that follows ends
	// the call: the charge itself reports nothing here.
	_ = call.Spend(min(call.Budget(), matcher.steps/stepsPerUnit))
	matcher.source, matcher.pattern, matcher.call = "", "", lua.CallContext{}
	pool.free = append(pool.free, matcher)
	if recovered := recover(); recovered != nil {
		failure, expected := recovered.(*patternFailure)
		if !expected {
			panic(recovered)
		}
		*count, *err = 0, call.RaiseString(failure.message)
		if failure.cause != nil {
			if errors.Is(failure.cause, lua.ErrInstructionLimit) {
				_ = call.Spend(call.Budget())
			}
			*err = failure.cause
		}
	}
}

// captureValue is one capture as a lua value: a string, or a position for "()".
func captureValue(call lua.CallContext, matcher *patternMatcher, index, start, end int) (lua.Value, error) {
	text, position, isPosition := matcher.capture(index, start, end)
	if isPosition {
		return lua.Integer(position), nil
	}
	return call.State().String(text)
}

// returnCaptures writes a match's captures as results from first on; a pattern without captures
// yields the whole match when whole is set.
func returnCaptures(call lua.CallContext, matcher *patternMatcher, first, start, end int, whole bool) (int, error) {
	count := matcher.level
	if count == 0 && whole {
		count = 1
	}
	for index := range count {
		value, err := captureValue(call, matcher, index, start, end)
		if err != nil {
			return 0, err
		}
		if err := call.SetResult(first+index, value); err != nil {
			return 0, err
		}
	}
	return first + count, nil
}

func findArguments(call lua.CallContext) (source, pattern string, start int, err error) {
	if source, err = call.StringArgument(0); err != nil {
		return
	}
	if pattern, err = call.StringArgument(1); err != nil {
		return
	}
	initial, err := call.OptionalInteger(2, 1)
	return source, pattern, int(startPosition(initial, len(source))) - 1, err
}

func (pool *matchers) search(call lua.CallContext, find bool) (count int, err error) {
	source, pattern, start, err := findArguments(call)
	if err != nil {
		return 0, err
	}
	if start > len(source) {
		return call.Return(lua.Nil())
	}
	if find && (call.Argument(3).Truth() || plainPattern(pattern)) {
		if err := spend(call, len(source)-start); err != nil {
			return 0, err
		}
		found := strings.Index(source[start:], pattern)
		if found < 0 {
			return call.Return(lua.Nil())
		}
		return call.Return(lua.Integer(int64(start+found+1)), lua.Integer(int64(start+found+len(pattern))))
	}
	anchored := strings.HasPrefix(pattern, "^")
	if anchored {
		pattern = pattern[1:]
	}
	matcher := pool.take(call, source, pattern)
	defer pool.end(call, matcher, &count, &err)
	for ; start <= len(source); start++ {
		if matcher.seeks && !anchored {
			if start = matcher.seek(start); start < 0 {
				break
			}
		}
		matcher.reset()
		if end := matcher.match(start, 0, maximumPatternDepth); end >= 0 {
			if !find {
				return returnCaptures(call, matcher, 0, start, end, true)
			}
			if _, err := call.Return(lua.Integer(int64(start+1)), lua.Integer(int64(end))); err != nil {
				return 0, err
			}
			return returnCaptures(call, matcher, 2, start, end, false)
		}
		if anchored {
			break
		}
	}
	return call.Return(lua.Nil())
}

func (pool *matchers) find(call lua.CallContext) (int, error)  { return pool.search(call, true) }
func (pool *matchers) match(call lua.CallContext) (int, error) { return pool.search(call, false) }

// gmatch returns a new function for every call. the iteration state lives in the go closure,
// which holds go strings and so nothing the collector needs to trace. the function captures the
// subject and the pattern all the same, as the reference's does: the debug library shows them.
func (pool *matchers) globalMatch(call lua.CallContext) (int, error) {
	source, pattern, start, err := findArguments(call)
	if err != nil {
		return 0, err
	}
	if start > len(source) {
		start = len(source) + 1
	}
	lastMatch := -1
	iterator, err := call.State().NewHostFunction(func(call lua.CallContext) (count int, err error) {
		matcher := pool.take(call, source, pattern)
		defer pool.end(call, matcher, &count, &err)
		for ; start <= len(source); start++ {
			if matcher.seeks {
				next := matcher.seek(start)
				if next < 0 {
					start = len(source) + 1
					break
				}
				start = next
			}
			matcher.reset()
			if end := matcher.match(start, 0, maximumPatternDepth); end >= 0 && end != lastMatch {
				from := start
				start, lastMatch = end, end
				return returnCaptures(call, matcher, 0, from, end, true)
			}
		}
		return 0, nil
	}, call.Argument(0), call.Argument(1))
	if err != nil {
		return 0, err
	}
	return call.Return(iterator)
}

func (pool *matchers) substitute(call lua.CallContext) (count int, err error) {
	source, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	pattern, err := call.StringArgument(1)
	if err != nil {
		return 0, err
	}
	replacement := call.Argument(2)
	switch replacement.Kind() {
	case lua.StringKind, lua.IntegerKind, lua.FloatKind, lua.TableKind, lua.FunctionKind:
	default:
		return 0, call.ArgumentTypeError(2, "string/function/table")
	}
	limit, err := call.OptionalInteger(3, int64(len(source))+1)
	if err != nil {
		return 0, err
	}
	anchored := strings.HasPrefix(pattern, "^")
	if anchored {
		pattern = pattern[1:]
	}
	matcher := pool.take(call, source, pattern)
	defer pool.end(call, matcher, &count, &err)
	var storage [256]byte
	result := storage[:0]
	position, lastMatch, matches, changed := 0, -1, int64(0), false
	for matches < limit {
		if matcher.seeks && !anchored {
			// what stands before the next place the pattern can match is kept as it is.
			next := matcher.seek(position)
			if next < 0 {
				break
			}
			result = append(result, source[position:next]...)
			position = next
		}
		matcher.reset()
		if end := matcher.match(position, 0, maximumPatternDepth); end >= 0 && end != lastMatch {
			matches++
			var replaced bool
			if result, replaced, err = appendReplacement(call, matcher, result, replacement, position, end); err != nil {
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
		if len(result) > lua.MaximumStringBytes {
			return 0, lua.ErrTooLarge
		}
	}
	if !changed {
		return call.Return(call.Argument(0), lua.Integer(matches))
	}
	result = append(result, source[position:]...)
	if _, err := call.ReturnBytes(result); err != nil {
		return 0, err
	}
	return 2, call.SetResult(1, lua.Integer(matches))
}

// appendReplacement appends what one match is replaced by and reports whether that differs from
// keeping the match: a false or nil result from a table or function keeps it.
func appendReplacement(call lua.CallContext, matcher *patternMatcher, result []byte, replacement lua.Value,
	start, end int) ([]byte, bool, error) {
	var value lua.Value
	switch replacement.Kind() {
	case lua.FunctionKind:
		var storage [4]lua.Value
		arguments := storage[:0]
		for index := range max(matcher.level, 1) {
			captured, err := captureValue(call, matcher, index, start, end)
			if err != nil {
				return result, false, err
			}
			arguments = append(arguments, captured)
		}
		var destination [1]lua.Value
		results, err := call.Call(replacement, arguments, destination[:0])
		if err != nil {
			return result, false, err
		}
		if len(results) != 0 {
			value = results[0]
		}
	case lua.TableKind:
		key, err := captureValue(call, matcher, 0, start, end)
		if err != nil {
			return result, false, err
		}
		if value, err = call.Index(replacement, key); err != nil {
			return result, false, err
		}
	default:
		template, _ := call.State().ToText(replacement)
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
					text = strconv.FormatInt(position, 10)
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
	text, valid := call.State().ToText(value)
	if !valid {
		matcher.fail("invalid replacement value (a " + value.TypeName() + ")")
	}
	return append(result, text...), true, nil
}
