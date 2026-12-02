package main

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// relayCommand lets go test launch the exact binary also measured by direct execution.
// go test supplies its own generated binary as arguments[1]; that argument is deliberately replaced.
func relayCommand(arguments []string) error {
	if len(arguments) < 2 {
		return fmt.Errorf("relay requires the measured binary and the go test binary")
	}
	command := exec.Command(arguments[0], arguments[2:]...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	return command.Run()
}

func launchCommand(arguments []string) error {
	flags := flag.NewFlagSet("launch", flag.ContinueOnError)
	output := flags.String("output", "", "new JSON result file")
	count := flags.Int("count", 7, "paired samples, at least 5")
	duration := flags.Duration("duration", 200*time.Millisecond, "minimum time per sample")
	pattern := flags.String("bench", "^BenchmarkKernel/Numeric$", "one Go benchmark")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if *output == "" || *count < 5 || *duration < 100*time.Millisecond {
		return fmt.Errorf("provide -output, at least 5 samples, and duration of at least 100ms")
	}
	if _, err := os.Stat(*output); err == nil || !os.IsNotExist(err) {
		return fmt.Errorf("output already exists or cannot be checked: %s", *output)
	}
	before, err := sourceDigest()
	if err != nil {
		return err
	}
	directory, err := os.MkdirTemp("", "lua-launch-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(directory)
	binary := filepath.Join(directory, "lua.test")
	environment := append(os.Environ(), "GOMAXPROCS=1")
	build := exec.Command("go", "test", "-c", "-o", binary, ".")
	build.Env = environment
	if contents, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("build: %w\n%s", err, contents)
	}
	contents, err := os.ReadFile(binary)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(contents)
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	relay := strconv.Quote(executable) + " relay " + strconv.Quote(binary)
	records := map[string]Record{
		"direct": {Benchmarks: make(map[string][]Sample)}, "go_test": {Benchmarks: make(map[string][]Sample)},
	}
	for sample := 0; sample < *count; sample++ {
		order := []string{"direct", "go_test"}
		if sample%2 != 0 {
			order[0], order[1] = order[1], order[0]
		}
		for _, path := range order {
			command := exec.Command(binary, "-test.run", "^$", "-test.bench", *pattern,
				"-test.benchmem", "-test.count", "1", "-test.benchtime", duration.String(), "-test.cpu", "1")
			if path == "go_test" {
				command = exec.Command("go", "test", "-exec", relay, "-run", "^$", "-bench", *pattern,
					"-benchmem", "-count", "1", "-benchtime", duration.String(), "-cpu", "1", ".")
			}
			command.Env = environment
			contents, err := command.CombinedOutput()
			if err != nil {
				return fmt.Errorf("%s: %w\n%s", path, err, contents)
			}
			parsed, err := parseBenchmarks(string(contents))
			if err != nil {
				return err
			}
			if len(parsed.Benchmarks) != 1 {
				return fmt.Errorf("launch comparison requires exactly one benchmark")
			}
			record := records[path]
			record.OperatingSystem, record.Architecture, record.CPU = parsed.OperatingSystem, parsed.Architecture, parsed.CPU
			for name, samples := range parsed.Benchmarks {
				record.Benchmarks[name] = append(record.Benchmarks[name], samples...)
				fmt.Printf("%s sample %d: %.0f ns/op\n", path, sample+1, samples[0].Nanoseconds)
			}
			records[path] = record
		}
	}
	for name, record := range records {
		if err := describeRecord(&record, *pattern, duration.String()); err != nil {
			return err
		}
		if record.SourceDigest != before {
			return fmt.Errorf("sources changed during measurement; discard this run")
		}
		records[name] = record
	}
	return writeJSON(*output, struct {
		BinaryDigest string            `json:"binary_sha256"`
		Records      map[string]Record `json:"records"`
	}{BinaryDigest: hex.EncodeToString(digest[:]), Records: records})
}
