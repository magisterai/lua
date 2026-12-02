package main

import "testing"

func TestPairedTimingFollowsSamples(test *testing.T) {
	before := []Sample{{Nanoseconds: 100}, {Nanoseconds: 200}, {Nanoseconds: 400}}
	after := []Sample{{Nanoseconds: 50}, {Nanoseconds: 100}, {Nanoseconds: 300}}
	ratios, err := pairedRatios(before, after)
	if err != nil || medianMetric(ratios, func(sample Sample) float64 { return sample.Nanoseconds }) != 0.5 {
		test.Fatalf("paired median lost pairing: %v, %v", ratios, err)
	}
	if _, err := pairedRatios(before, after[:1]); err == nil {
		test.Fatal("accepted different sample counts")
	}
	if _, err := pairedRatios([]Sample{{}}, []Sample{{}}); err == nil {
		test.Fatal("accepted zero timing")
	}
}

func TestPairedSampleConsistency(test *testing.T) {
	contents := "goos: darwin\ngoarch: arm64\ncpu: Example CPU\nBenchmarkExample 100 100 ns/op 0 B/op 0 allocs/op\n"
	sample, err := parseBenchmarks(contents)
	if err != nil {
		test.Fatal(err)
	}
	record := Record{Benchmarks: make(map[string][]Sample)}
	if err := appendSample(&record, sample); err != nil {
		test.Fatal(err)
	}
	sample.CPU = "another CPU"
	if err := appendSample(&record, sample); err == nil {
		test.Fatal("accepted different hardware")
	}
	sample.CPU = record.CPU
	sample.Benchmarks["unexpected"] = []Sample{{Nanoseconds: 100}}
	if err := appendSample(&record, sample); err == nil {
		test.Fatal("accepted changed benchmark set")
	}
	delete(sample.Benchmarks, "unexpected")
	sample.Benchmarks["BenchmarkExample"] = append(sample.Benchmarks["BenchmarkExample"], Sample{Nanoseconds: 100})
	if err := appendSample(&record, sample); err == nil {
		test.Fatal("accepted duplicate measurements in one sample")
	}
}
