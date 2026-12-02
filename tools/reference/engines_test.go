package main

import (
	"runtime"
	"testing"

	shopify "github.com/Shopify/go-lua"
)

func TestGoEnginesRunSharedWorkloads(test *testing.T) {
	for name, prepare := range map[string]func(string) (func(), func()){
		"current": prepareCurrent, "original_go": prepareOriginal, "shopify_go": prepareShopify,
	} {
		for _, workload := range comparisonWorkloads() {
			test.Run(name+"/"+workload.Name, func(test *testing.T) {
				if name == "shopify_go" && shopifyUnsupported[workload.Name] != "" {
					test.Skip(shopifyUnsupported[workload.Name])
				}
				run, close := prepare(workload.Name)
				defer close()
				for range 3 {
					runtime.GC()
					run() // Every adapter checks the result and must retain its inputs between calls.
				}
			})
		}
	}
}

// This pins the observed incompatibility so a future upstream fix prompts removal of the exclusion.
func TestShopifyKnownNumericErrorMismatch(test *testing.T) {
	state := shopify.NewState()
	shopify.OpenLibraries(state)
	if err := shopify.DoString(state, "local ok,value=pcall(error,23); return ok,value"); err != nil {
		test.Fatal(err)
	}
	if state.ToBoolean(1) || state.TypeOf(2) != shopify.TypeString {
		test.Fatal("numeric error behavior changed; review the ProtectedFailure exclusion")
	}
}

func TestEngineOrderBalancesPositions(test *testing.T) {
	for _, count := range []int{3, 4} {
		positions := make([][]int, count)
		for engine := range count {
			positions[engine] = make([]int, count)
		}
		for sample := range count * 2 {
			seen := make(map[int]bool)
			for offset := range count {
				engine := enginePosition(sample, offset, count)
				if engine < 0 || engine >= count || seen[engine] {
					test.Fatal("engine ordering lost or repeated an engine")
				}
				seen[engine] = true
				positions[engine][offset]++
			}
		}
		for _, counts := range positions {
			for _, occurrences := range counts {
				if occurrences != 2 {
					test.Fatalf("engine appears in position %d times, want two", occurrences)
				}
			}
		}
	}
}
