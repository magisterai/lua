package main

import (
	"fmt"
	"math"
	"reflect"
	"sort"
)

func benchmarkNames(benchmarks map[string][]Sample) []string {
	names := make([]string, 0, len(benchmarks))
	for name := range benchmarks {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func medianMetric(samples []Sample, metric func(Sample) float64) float64 {
	values := make([]float64, len(samples))
	for position, sample := range samples {
		values[position] = metric(sample)
	}
	sort.Float64s(values)
	middle := len(values) / 2
	if len(values)%2 == 0 {
		return (values[middle-1] + values[middle]) / 2
	}
	return values[middle]
}

func validateRecord(record Record) error {
	if record.Version != 1 || record.Machine == "" || record.GoVersion == "" || record.Processors != 1 {
		return fmt.Errorf("unsupported record or missing execution metadata")
	}
	if record.CPU == "" || record.OperatingSystem == "" || record.Architecture == "" || record.Duration == "" {
		return fmt.Errorf("hardware or benchmark settings missing")
	}
	if len(record.Benchmarks) == 0 {
		return fmt.Errorf("benchmark record is empty")
	}
	for name, samples := range record.Benchmarks {
		if len(samples) < 5 {
			return fmt.Errorf("%s needs at least five samples", name)
		}
		for _, sample := range samples {
			for _, metric := range []float64{sample.Nanoseconds, sample.Bytes, sample.Allocations} {
				if metric < 0 || math.IsNaN(metric) || math.IsInf(metric, 0) {
					return fmt.Errorf("%s contains invalid samples", name)
				}
			}
			if sample.Nanoseconds == 0 {
				return fmt.Errorf("%s contains a zero timing sample", name)
			}
		}
	}
	return nil
}

func compareRecords(baseline, current Record, threshold float64) ([]string, error) {
	if math.IsNaN(threshold) || math.IsInf(threshold, 0) || threshold < 0 || threshold > 1 {
		return nil, fmt.Errorf("invalid regression threshold")
	}
	if err := validateRecord(baseline); err != nil {
		return nil, err
	}
	if err := validateRecord(current); err != nil {
		return nil, err
	}
	if baseline.Machine != current.Machine || baseline.CPU != current.CPU ||
		baseline.GoVersion != current.GoVersion || baseline.OperatingSystem != current.OperatingSystem ||
		baseline.Architecture != current.Architecture || baseline.Processors != current.Processors ||
		baseline.Pattern != current.Pattern || baseline.Duration != current.Duration ||
		!reflect.DeepEqual(baseline.Settings, current.Settings) {
		return nil, fmt.Errorf("environment mismatch: use the same machine, Go version, settings, and flags")
	}
	if !reflect.DeepEqual(benchmarkNames(baseline.Benchmarks), benchmarkNames(current.Benchmarks)) {
		return nil, fmt.Errorf("benchmark set changed: review cases before updating the baseline")
	}
	var problems []string
	for _, name := range benchmarkNames(baseline.Benchmarks) {
		previous, next := baseline.Benchmarks[name], current.Benchmarks[name]
		oldTime := medianMetric(previous, func(sample Sample) float64 { return sample.Nanoseconds })
		newTime := medianMetric(next, func(sample Sample) float64 { return sample.Nanoseconds })
		if newTime > oldTime*(1+threshold) {
			problems = append(problems, fmt.Sprintf("%s: median execution time increased %.1f%%", name,
				(newTime/oldTime-1)*100))
		}
		for _, metric := range []struct {
			name  string
			value func(Sample) float64
		}{
			{"bytes/op", func(sample Sample) float64 { return sample.Bytes }},
			{"allocations/op", func(sample Sample) float64 { return sample.Allocations }},
		} {
			before, after := medianMetric(previous, metric.value), medianMetric(next, metric.value)
			if after > before {
				problems = append(problems, fmt.Sprintf("%s: %s increased from %g to %g", name,
					metric.name, before, after))
			}
		}
		_, previousStorage := previous[0].Metrics["retained-B/table"]
		_, nextStorage := next[0].Metrics["retained-B/table"]
		if previousStorage || nextStorage {
			for _, samples := range [][]Sample{previous, next} {
				for _, sample := range samples {
					storage, present := sample.Metrics["retained-B/table"]
					if !present || storage < 0 || math.IsNaN(storage) || math.IsInf(storage, 0) {
						return nil, fmt.Errorf("%s: retained storage measurements missing or invalid", name)
					}
				}
			}
			storage := func(sample Sample) float64 { return sample.Metrics["retained-B/table"] }
			before, after := medianMetric(previous, storage), medianMetric(next, storage)
			if after > before {
				problems = append(problems, fmt.Sprintf("%s: retained table bytes increased from %g to %g", name,
					before, after))
			}
		}
	}
	return problems, nil
}
