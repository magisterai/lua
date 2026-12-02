package main

import (
	"math"
	"strings"
	"testing"
)

func exampleRecord(time float64) Record {
	return Record{
		Version: 1, GoVersion: "test-go", OperatingSystem: "test-os", Architecture: "test-architecture",
		CPU: "test-cpu", Machine: "test-machine", Processors: 1, Pattern: "BenchmarkExample", Duration: "200ms",
		Benchmarks: map[string][]Sample{
			"BenchmarkExample": {{Nanoseconds: time}, {Nanoseconds: time}, {Nanoseconds: time},
				{Nanoseconds: time}, {Nanoseconds: time}},
		},
	}
}

func TestParseBenchmarkOutput(test *testing.T) {
	contents := "goos: darwin\ngoarch: arm64\ncpu: Example CPU\n" +
		"BenchmarkCopy-1 1000 12.5 ns/op 1024 MB/s 0 B/op 0 allocs/op\n" +
		"BenchmarkCopy-1 1000 13.5 ns/op 1024 MB/s 0 B/op 0 allocs/op\nPASS\n"
	record, err := parseBenchmarks(contents)
	if err != nil || len(record.Benchmarks["BenchmarkCopy"]) != 2 || record.CPU != "Example CPU" {
		test.Fatalf("parsing failed: %+v, %v", record, err)
	}
	if record.Benchmarks["BenchmarkCopy"][0].Metrics["MB/s"] != 1024 {
		test.Fatal("additional benchmark metrics were discarded")
	}
	storage := strings.ReplaceAll(contents, "1024 MB/s", "65536 retained-B/table 4096 array-slots/table")
	stored, err := parseBenchmarks(storage)
	if err != nil || stored.Benchmarks["BenchmarkCopy"][0].Metrics["retained-B/table"] != 65536 {
		test.Fatal("partition storage measurements were discarded")
	}
	for _, invalid := range []string{"", strings.ReplaceAll(contents, "12.5", "NaN"),
		strings.ReplaceAll(contents, "0 allocs/op", "0 missing")} {
		if _, err := parseBenchmarks(invalid); err == nil {
			test.Fatal("malformed or incomplete results accepted")
		}
	}
}

func TestRegressionChecks(test *testing.T) {
	baseline, current := exampleRecord(100), exampleRecord(110)
	if problems, err := compareRecords(baseline, current, 0.15); err != nil || len(problems) != 0 {
		test.Fatal("normal variation should pass")
	}
	current = exampleRecord(120)
	for position := range current.Benchmarks["BenchmarkExample"] {
		current.Benchmarks["BenchmarkExample"][position].Allocations = 1
		current.Benchmarks["BenchmarkExample"][position].Bytes = 16
	}
	if problems, err := compareRecords(baseline, current, 0.15); err != nil || len(problems) != 3 {
		test.Fatalf("did not detect time, bytes, and allocation regressions: %v, %v", problems, err)
	}
	current = exampleRecord(100)
	current.Benchmarks["BenchmarkExample"][0].Nanoseconds = 1000
	if problems, err := compareRecords(baseline, current, 0.15); err != nil || len(problems) != 0 {
		test.Fatal("one outlier should not change the median")
	}
}

func TestRetainedStorageRegressionAndMissingMetrics(test *testing.T) {
	baseline, current := exampleRecord(100), exampleRecord(100)
	for index := range baseline.Benchmarks["BenchmarkExample"] {
		baseline.Benchmarks["BenchmarkExample"][index].Metrics = map[string]float64{"retained-B/table": 128}
		current.Benchmarks["BenchmarkExample"][index].Metrics = map[string]float64{"retained-B/table": 256}
	}
	if problems, err := compareRecords(baseline, current, 0.15); err != nil || len(problems) != 1 {
		test.Fatalf("retained storage regression was not detected: %v, %v", problems, err)
	}
	current.Benchmarks["BenchmarkExample"][2].Metrics = nil
	if _, err := compareRecords(baseline, current, 0.15); err == nil {
		test.Fatal("incomplete retained storage measurements accepted")
	}
}

func TestIncompatibleRecordsAreRejected(test *testing.T) {
	changes := []func(*Record){
		func(record *Record) { record.Machine = "another machine" },
		func(record *Record) { record.GoVersion = "another Go version" },
		func(record *Record) { record.Duration = "1s" },
		func(record *Record) { record.Settings = map[string]string{"GOGC": "off"} },
		func(record *Record) { delete(record.Benchmarks, "BenchmarkExample") },
		func(record *Record) {
			record.Benchmarks["BenchmarkExample"] = record.Benchmarks["BenchmarkExample"][:2]
		},
		func(record *Record) { record.Benchmarks["BenchmarkExample"][0].Nanoseconds = math.NaN() },
	}
	for _, change := range changes {
		baseline, current := exampleRecord(100), exampleRecord(100)
		change(&current)
		if _, err := compareRecords(baseline, current, 0.15); err == nil {
			test.Fatal("incompatible record accepted")
		}
	}
	if _, err := compareRecords(exampleRecord(1), exampleRecord(1), math.NaN()); err == nil {
		test.Fatal("NaN threshold accepted")
	}
}
