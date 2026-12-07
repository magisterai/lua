package main

import "github.com/magisterai/lua/internal/benchmarks"

const repetitions = 1000
const warmup = 50

func comparisonWorkloads() []benchmarks.Workload {
	var result []benchmarks.Workload
	for _, workload := range benchmarks.All {
		if !workload.Collect {
			result = append(result, workload)
		}
	}
	return result
}

func expectedResult(name string) int64 { return benchmarks.Find(name).Expected }
