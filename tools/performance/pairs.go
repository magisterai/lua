package main

import (
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"time"
)

type binaryIdentity struct {
	SHA256    string            `json:"sha256"`
	GoVersion string            `json:"go_version"`
	Settings  map[string]string `json:"build_settings"`
}

type pairedRecord struct {
	Binaries map[string]binaryIdentity `json:"binaries"`
	Records  map[string]Record         `json:"records"`
}

func identifyBinary(path string) (binaryIdentity, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return binaryIdentity{}, err
	}
	information, err := buildinfo.ReadFile(path)
	if err != nil {
		return binaryIdentity{}, err
	}
	digest := sha256.Sum256(contents)
	identity := binaryIdentity{
		SHA256: hex.EncodeToString(digest[:]), GoVersion: information.GoVersion, Settings: make(map[string]string),
	}
	for _, setting := range information.Settings {
		identity.Settings[setting.Key] = setting.Value
	}
	return identity, nil
}

// pairCommand compares saved binaries in alternating order. Binary digests identify
// the measured code; the current source tree is deliberately not attributed to either binary.
func pairCommand(arguments []string) error {
	flags := flag.NewFlagSet("pair", flag.ContinueOnError)
	before := flags.String("before", "", "saved baseline test binary")
	after := flags.String("after", "", "saved candidate test binary")
	output := flags.String("output", "", "new JSON result file")
	count := flags.Int("count", 9, "alternating pairs, at least 5")
	duration := flags.Duration("duration", 200*time.Millisecond, "minimum time per sample")
	pattern := flags.String("bench", defaultPattern, "Go benchmark pattern")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if *before == "" || *after == "" || *output == "" || *count < 5 || *duration < 100*time.Millisecond {
		return fmt.Errorf("provide -before, -after, -output, at least 5 pairs, and duration of at least 100ms")
	}
	if _, err := os.Stat(*output); err == nil || !os.IsNotExist(err) {
		return fmt.Errorf("output already exists or cannot be checked: %s", *output)
	}
	paths := map[string]string{"before": *before, "after": *after}
	paired := pairedRecord{Binaries: make(map[string]binaryIdentity), Records: make(map[string]Record)}
	for _, name := range []string{"before", "after"} {
		path, err := filepath.Abs(paths[name])
		if err != nil {
			return err
		}
		paths[name] = path
		identity, err := identifyBinary(path)
		if err != nil {
			return err
		}
		paired.Binaries[name] = identity
		paired.Records[name] = Record{Benchmarks: make(map[string][]Sample)}
	}
	previous, next := paired.Binaries["before"], paired.Binaries["after"]
	if previous.GoVersion != next.GoVersion || !reflect.DeepEqual(previous.Settings, next.Settings) {
		return fmt.Errorf("binaries have different Go versions or build settings")
	}
	for pair := 0; pair < *count; pair++ {
		order := []string{"before", "after"}
		if pair%2 != 0 {
			order[0], order[1] = order[1], order[0]
		}
		for _, name := range order {
			command := exec.Command(paths[name], "-test.run", "^$", "-test.bench", *pattern,
				"-test.count", "1", "-test.benchtime", duration.String(), "-test.benchmem", "-test.cpu", "1")
			command.Env = append(os.Environ(), "GOMAXPROCS=1")
			contents, err := command.CombinedOutput()
			if err != nil {
				return fmt.Errorf("%s: %w\n%s", name, err, contents)
			}
			sample, err := parseBenchmarks(string(contents))
			if err != nil {
				return err
			}
			record := paired.Records[name]
			if err := appendSample(&record, sample); err != nil {
				return err
			}
			paired.Records[name] = record
		}
		fmt.Printf("Completed pair %d of %d.\n", pair+1, *count)
	}
	for _, name := range []string{"before", "after"} {
		identity, err := identifyBinary(paths[name])
		if err != nil || !reflect.DeepEqual(identity, paired.Binaries[name]) {
			return fmt.Errorf("%s binary changed during measurement or could not be read: %v", name, err)
		}
		record := paired.Records[name]
		if err := describeRecord(&record, *pattern, duration.String()); err != nil {
			return err
		}
		record.SourceDigest = ""
		record.GoVersion = identity.GoVersion
		paired.Records[name] = record
	}
	problems, err := compareRecords(paired.Records["before"], paired.Records["after"], 0.15)
	if err != nil {
		return err
	}
	if err := writeJSON(*output, paired); err != nil {
		return err
	}
	for _, name := range benchmarkNames(paired.Records["before"].Benchmarks) {
		beforeSamples := paired.Records["before"].Benchmarks[name]
		afterSamples := paired.Records["after"].Benchmarks[name]
		ratios, err := pairedRatios(beforeSamples, afterSamples)
		if err != nil {
			return err
		}
		timing := func(sample Sample) float64 { return sample.Nanoseconds }
		fmt.Printf("%-38s %10.2f -> %10.2f ns/op; median paired change %+6.2f%%\n", name,
			medianMetric(beforeSamples, timing), medianMetric(afterSamples, timing),
			(medianMetric(ratios, timing)-1)*100)
	}
	for _, problem := range problems {
		fmt.Fprintln(os.Stderr, problem)
	}
	if len(problems) != 0 {
		return fmt.Errorf("%d regression checks failed; paired measurements were saved", len(problems))
	}
	return nil
}

func appendSample(record *Record, sample Record) error {
	if len(record.Benchmarks) != 0 && (!reflect.DeepEqual(benchmarkNames(record.Benchmarks),
		benchmarkNames(sample.Benchmarks)) || record.CPU != sample.CPU ||
		record.OperatingSystem != sample.OperatingSystem || record.Architecture != sample.Architecture) {
		return fmt.Errorf("benchmark set or machine changed between samples")
	}
	for name, values := range sample.Benchmarks {
		if len(values) != 1 {
			return fmt.Errorf("%s: expected exactly one measurement per pair", name)
		}
	}
	record.CPU, record.OperatingSystem, record.Architecture = sample.CPU, sample.OperatingSystem, sample.Architecture
	for name, values := range sample.Benchmarks {
		record.Benchmarks[name] = append(record.Benchmarks[name], values[0])
	}
	return nil
}

func pairedRatios(before, after []Sample) ([]Sample, error) {
	if len(before) != len(after) || len(before) == 0 {
		return nil, fmt.Errorf("paired samples must have equal nonzero counts")
	}
	ratios := make([]Sample, len(before))
	for index := range before {
		if before[index].Nanoseconds <= 0 || after[index].Nanoseconds <= 0 {
			return nil, fmt.Errorf("paired timing must be positive")
		}
		ratios[index].Nanoseconds = after[index].Nanoseconds / before[index].Nanoseconds
	}
	return ratios, nil
}
