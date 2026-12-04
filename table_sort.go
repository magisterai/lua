package lua

import "math"

// the sort is the reference implementation's quicksort, step for step, so that elements that
// compare equal end up in the same order there and here, and an inconsistent comparison
// function is detected at the same point. it reads and writes the table as it goes, with
// metamethods, exactly as the reference does.
type sorter struct {
	items      sequence
	comparator Value
	// scratch is the stack index of three slots that keep the values in hand reachable while
	// a comparison function or a metamethod runs.
	scratch int
}

const sortRandomizeAbove = 100

func tableSort(call CallContext) (int, error) {
	items, err := call.sequence(0, sequenceRead|sequenceWrite|sequenceLength)
	if err != nil {
		return 0, err
	}
	length, err := items.length()
	if err != nil {
		return 0, err
	}
	if length <= 1 {
		return 0, nil
	}
	if length >= math.MaxInt32 {
		return 0, call.argumentError(1, "array too big")
	}
	comparator := call.argument(1)
	if comparator.Kind() != NilKind && comparator.Kind() != FunctionKind {
		return 0, call.typeMismatch(1, "function")
	}
	thread := call.thread
	sorting := sorter{items: items, comparator: comparator, scratch: call.base + max(call.argumentCount, 2)}
	if required := sorting.scratch + 3; required > thread.stackTop {
		previous := thread.stackTop
		thread.resizeStack(required)
		clear(thread.stack[previous:required])
	}
	// a collection can only run inside a comparison function or a metamethod, whose frame lies
	// above these slots; they are then part of this function's frame and are marked with it.
	clear(thread.stack[sorting.scratch : sorting.scratch+3])
	return 0, sorting.sort(1, length, 0)
}

// get reads an element into a scratch slot.
func (sorting *sorter) get(index int64, slot int) (Value, error) {
	value, err := sorting.items.get(index)
	sorting.items.call.thread.stack[sorting.scratch+slot] = value
	return value, err
}

// set2 writes two elements, as the reference's helper of that name does.
func (sorting *sorter) set2(first int64, firstValue Value, second int64, secondValue Value) error {
	if err := sorting.items.set(first, firstValue); err != nil {
		return err
	}
	return sorting.items.set(second, secondValue)
}

func (sorting *sorter) less(left, right Value) (bool, error) {
	call := sorting.items.call
	if sorting.comparator.Kind() == NilKind {
		return call.lessThan(left, right)
	}
	arguments, destination := [2]Value{left, right}, [1]Value{}
	results, err := call.Call(sorting.comparator, arguments[:], destination[:0])
	if err != nil {
		return false, err
	}
	call.thread.dropRoots(sorting.items.roots)
	return len(results) != 0 && results[0].Truth(), nil
}

func (sorting *sorter) invalidOrder() error {
	return sorting.items.call.thread.raiseText("invalid order function for sorting")
}

// partition arranges the elements between lower and upper around the pivot, which the caller
// has put at upper-1, and returns where the pivot ends up.
func (sorting *sorter) partition(lower, upper int64, pivot Value) (int64, error) {
	left, right := lower, upper-1
	for {
		var leftValue, rightValue Value
		for {
			left++
			var err error
			if leftValue, err = sorting.get(left, 1); err != nil {
				return 0, err
			}
			less, err := sorting.less(leftValue, pivot)
			if err != nil {
				return 0, err
			}
			if !less {
				break
			}
			if left == upper-1 {
				return 0, sorting.invalidOrder()
			}
		}
		for {
			right--
			var err error
			if rightValue, err = sorting.get(right, 2); err != nil {
				return 0, err
			}
			less, err := sorting.less(pivot, rightValue)
			if err != nil {
				return 0, err
			}
			if !less {
				break
			}
			if right < left {
				return 0, sorting.invalidOrder()
			}
		}
		if right < left {
			return left, sorting.set2(upper-1, leftValue, left, pivot)
		}
		if err := sorting.set2(left, rightValue, right, leftValue); err != nil {
			return 0, err
		}
	}
}

func (sorting *sorter) sort(lower, upper int64, random uint64) error {
	for lower < upper {
		lowerValue, err := sorting.get(lower, 1)
		if err != nil {
			return err
		}
		upperValue, err := sorting.get(upper, 2)
		if err != nil {
			return err
		}
		less, err := sorting.less(upperValue, lowerValue)
		if err != nil {
			return err
		}
		if less {
			if err := sorting.set2(lower, upperValue, upper, lowerValue); err != nil {
				return err
			}
		}
		if upper-lower == 1 {
			return nil
		}
		middle := (lower + upper) / 2
		if upper-lower >= sortRandomizeAbove && random != 0 {
			quarter := (upper - lower) / 4
			middle = int64((random^uint64(lower)^uint64(upper))%uint64(quarter*2)) + lower + quarter
		}
		middleValue, err := sorting.get(middle, 0)
		if err != nil {
			return err
		}
		if lowerValue, err = sorting.get(lower, 1); err != nil {
			return err
		}
		if less, err = sorting.less(middleValue, lowerValue); err != nil {
			return err
		}
		if less {
			if err := sorting.set2(middle, lowerValue, lower, middleValue); err != nil {
				return err
			}
		} else {
			if upperValue, err = sorting.get(upper, 2); err != nil {
				return err
			}
			if less, err = sorting.less(upperValue, middleValue); err != nil {
				return err
			}
			if less {
				if err := sorting.set2(middle, upperValue, upper, middleValue); err != nil {
					return err
				}
			}
		}
		if upper-lower == 2 {
			return nil
		}
		pivot, err := sorting.get(middle, 0)
		if err != nil {
			return err
		}
		beforeUpper, err := sorting.get(upper-1, 1)
		if err != nil {
			return err
		}
		if err := sorting.set2(middle, beforeUpper, upper-1, pivot); err != nil {
			return err
		}
		position, err := sorting.partition(lower, upper, pivot)
		if err != nil {
			return err
		}
		var smaller int64
		if position-lower < upper-position {
			if err := sorting.sort(lower, position-1, random); err != nil {
				return err
			}
			smaller, lower = position-lower, position+1
		} else {
			if err := sorting.sort(position+1, upper, random); err != nil {
				return err
			}
			smaller, upper = upper-position, position-1
		}
		if (upper-lower)/128 > smaller {
			// the partitions are badly unbalanced; choose pivots a script cannot predict.
			random = sorting.items.call.thread.libraries.random.next() | 1
		}
	}
	return nil
}
