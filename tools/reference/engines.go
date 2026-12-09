package main

import (
	implementation "github.com/magisterai/lua"
	"github.com/magisterai/lua/internal/benchmarks"
	"github.com/magisterai/lua/library"
	reference "github.com/yuin/gopher-lua"
)

func prepareCurrent(name string) (func(), func()) {
	specification := benchmarks.Find(name)
	state := implementation.NewState()
	program, err := implementation.Compile("benchmark.lua", specification.Source)
	check(err)
	var libraries []implementation.Library
	if specification.Base || specification.Strings || specification.Coroutines {
		libraries = append(libraries, implementation.Base)
	}
	if specification.Coroutines {
		libraries = append(libraries, implementation.Coroutine)
	}
	if specification.Strings {
		libraries = append(libraries, library.String)
	}
	environment, err := state.NewEnvironment(libraries...)
	check(err)
	loaded, err := state.LoadWithEnvironment(program, environment)
	check(err)
	chunk, err := loaded.Function(0)
	check(err)
	created, err := state.Call(chunk, nil, nil)
	check(err)
	function := created[0]
	root, err := state.Retain(function)
	check(err)
	arguments := []implementation.Value{implementation.Integer(int64(specification.Iterations))}
	if specification.Input == "array" || specification.Input == "field" || specification.Input == "sparse" {
		capacity := 0
		if specification.Input == "array" {
			capacity = specification.Iterations
		}
		table, err := state.NewTable(capacity)
		check(err)
		if specification.Input == "array" || specification.Input == "sparse" {
			for position := 1; position <= specification.Iterations; position++ {
				value := implementation.Integer(int64(position))
				key := value
				if specification.Input == "sparse" {
					key = implementation.Integer(int64(position * 2))
				}
				check(state.Set(table, key, value))
			}
		} else {
			key, err := state.String("field")
			check(err)
			check(state.Set(table, key, implementation.Integer(7)))
		}
		arguments = []implementation.Value{table, implementation.Integer(int64(specification.Iterations))}
	}
	if specification.Input == "host" {
		host, err := state.NewHostFunction(func(call implementation.CallContext) (int, error) {
			value, err := implementation.AddValues(call.Argument(0), implementation.Integer(1))
			if err != nil {
				return 0, err
			}
			return 1, call.SetResult(0, value)
		})
		check(err)
		arguments = append(arguments, host)
	}
	if specification.Input == "reentry" {
		host, err := state.NewHostFunction(func(call implementation.CallContext) (int, error) {
			arguments := [1]implementation.Value{call.Argument(1)}
			var destination [1]implementation.Value
			results, err := call.Call(call.Argument(0), arguments[:], destination[:0])
			if err != nil {
				return 0, err
			}
			return 1, call.SetResult(0, results[0])
		})
		check(err)
		arguments = append(arguments, host)
	}
	for _, argument := range arguments {
		_, err := state.Retain(argument)
		check(err)
	}
	results := make([]implementation.Value, 0, 1)
	return func() {
		var err error
		results, err = state.Call(function, arguments, results[:0])
		check(err)
		if len(results) != 1 || !results[0].Equal(implementation.Integer(expectedResult(name))) {
			panic("incorrect current implementation result")
		}
	}, func() { root.Close(); loaded.Close(); _, err := state.Close(); check(err) }
}

func prepareOriginal(name string) (func(), func()) {
	specification := benchmarks.Find(name)
	state := reference.NewState()
	check(state.DoString(specification.Source))
	function := state.Get(-1)
	state.Pop(1)
	arguments := []reference.LValue{reference.LNumber(specification.Iterations)}
	if specification.Input == "array" || specification.Input == "field" || specification.Input == "sparse" {
		table := state.NewTable()
		if specification.Input == "array" || specification.Input == "sparse" {
			for position := 1; position <= specification.Iterations; position++ {
				key := position
				if specification.Input == "sparse" {
					key *= 2
				}
				table.RawSetInt(key, reference.LNumber(position))
			}
		} else {
			table.RawSetString("field", reference.LNumber(7))
		}
		arguments = []reference.LValue{table, reference.LNumber(specification.Iterations)}
	}
	if specification.Input == "host" {
		host := state.NewFunction(func(state *reference.LState) int {
			state.Push(reference.LNumber(state.CheckNumber(1) + 1))
			return 1
		})
		arguments = append(arguments, host)
	}
	if specification.Input == "reentry" {
		host := state.NewFunction(func(state *reference.LState) int {
			check(state.CallByParam(reference.P{Fn: state.CheckFunction(1), NRet: 1, Protect: true}, state.Get(2)))
			return 1
		})
		arguments = append(arguments, host)
	}
	return func() {
		check(state.CallByParam(reference.P{Fn: function, NRet: 1, Protect: true}, arguments...))
		value := state.Get(-1)
		if value != reference.LNumber(expectedResult(name)) {
			panic("incorrect original implementation result")
		}
		state.Pop(1)
	}, state.Close
}
