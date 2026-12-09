package main

import (
	shopify "github.com/Shopify/go-lua"
	"github.com/magisterai/lua/internal/benchmarks"
)

// The pinned upstream error function turns numeric error values into location-prefixed strings.
// Keep the shared workload unchanged and record the incompatibility instead of timing a wrong result.
var shopifyUnsupported = map[string]string{
	"ProtectedFailure": "error(number) returns a location-prefixed string; the shared workload requires a numeric error",
	"StringFind":       "string patterns are not implemented",
	"StringMatch":      "string patterns are not implemented",
	"StringGsub":       "string patterns are not implemented",
	"StringGmatch":     "string patterns are not implemented",
	"CoroutineWrap":    "coroutines are not implemented",
	"CoroutineSwitch":  "coroutines are not implemented",
}

func prepareShopify(name string) (func(), func()) {
	specification := benchmarks.Find(name)
	state := shopify.NewState()
	shopify.OpenLibraries(state)
	check(shopify.DoString(state, specification.Source))
	// Keep the function and its arguments on the stack as roots between measured calls.
	switch specification.Input {
	case "array", "sparse":
		state.NewTable()
		for position := 1; position <= specification.Iterations; position++ {
			key := position
			if specification.Input == "sparse" {
				key *= 2
			}
			state.PushInteger(position)
			state.RawSetInt(-2, key)
		}
	case "field":
		state.NewTable()
		state.PushInteger(7)
		state.SetField(-2, "field")
	}
	state.PushInteger(specification.Iterations)
	switch specification.Input {
	case "host":
		state.PushGoFunction(func(state *shopify.State) int {
			state.PushNumber(shopify.CheckNumber(state, 1) + 1)
			return 1
		})
	case "reentry":
		state.PushGoFunction(func(state *shopify.State) int {
			state.PushValue(1)
			state.PushValue(2)
			check(state.ProtectedCall(1, 1, 0))
			return 1
		})
	}
	base := state.Top()
	if !state.CheckStack(base) {
		panic("Shopify reference stack cannot hold benchmark arguments")
	}
	return func() {
		for index := 1; index <= base; index++ {
			state.PushValue(index)
		}
		check(state.ProtectedCall(base-1, 1, 0))
		value, valid := state.ToNumber(-1)
		if !valid || value != float64(expectedResult(name)) {
			panic("incorrect Shopify implementation result")
		}
		state.Pop(1)
	}, func() { state.SetTop(0) }
}
