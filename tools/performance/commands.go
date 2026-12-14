// Command performance records repeated benchmarks and checks a matching-machine baseline.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"
)

const defaultPattern = "^Benchmark(Value|Table|Kernel|Collection|Source|Compile|Extended|Lifecycle|" +
	"Boundary|CapturedRecursion|Control|ErrorBoundary|Activation|Environment)"

func main() {
	if len(os.Args) < 2 {
		fail(fmt.Errorf("usage: performance record|compare|launch|pair [flags]"))
	}
	var err error
	switch os.Args[1] {
	case "record":
		err = recordCommand(os.Args[2:])
	case "compare":
		err = compareCommand(os.Args[2:])
	case "launch":
		err = launchCommand(os.Args[2:])
	case "pair":
		err = pairCommand(os.Args[2:])
	case "relay":
		err = relayCommand(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func recordCommand(arguments []string) error {
	flags := flag.NewFlagSet("record", flag.ContinueOnError)
	output := flags.String("output", "", "new JSON result file; existing files are never overwritten")
	count := flags.Int("count", 9, "samples per benchmark, at least 5")
	duration := flags.Duration("duration", 200*time.Millisecond, "minimum time per sample")
	pattern := flags.String("bench", defaultPattern, "Go benchmark pattern")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if *output == "" || *count < 5 || *duration < 100*time.Millisecond {
		return fmt.Errorf("provide -output, at least 5 samples, and a duration of at least 100ms")
	}
	if _, err := os.Stat(*output); err == nil || !os.IsNotExist(err) {
		return fmt.Errorf("output already exists or cannot be checked: %s", *output)
	}
	before, err := sourceDigest()
	if err != nil {
		return err
	}
	command := exec.Command("go", "test", "-run", "^$", "-bench", *pattern, "-benchmem",
		"-count", strconv.Itoa(*count), "-benchtime", duration.String(), "-cpu", "1", ".")
	command.Env = append(os.Environ(), "GOMAXPROCS=1")
	contents, err := command.CombinedOutput()
	fmt.Print(string(contents))
	if err != nil {
		return fmt.Errorf("benchmark execution failed: %w", err)
	}
	record, err := parseBenchmarks(string(contents))
	if err != nil {
		return err
	}
	if err := describeRecord(&record, *pattern, duration.String()); err != nil {
		return err
	}
	if record.SourceDigest != before {
		return fmt.Errorf("sources changed during measurement; discard this run")
	}
	for name, samples := range record.Benchmarks {
		if len(samples) != *count {
			return fmt.Errorf("%s has %d samples, want %d", name, len(samples), *count)
		}
	}
	return writeRecord(*output, record)
}

func describeRecord(record *Record, pattern, duration string) error {
	hostname, err := os.Hostname()
	if err != nil {
		return err
	}
	record.Version, record.RecordedAt = 1, time.Now().UTC().Format(time.RFC3339)
	record.GoVersion, record.Machine = runtime.Version(), hostname
	record.Pattern, record.Duration, record.Processors = pattern, duration, 1
	record.Settings = make(map[string]string)
	for _, setting := range []string{"GOGC", "GOMEMLIMIT", "GOEXPERIMENT", "GOFLAGS", "GODEBUG", "CGO_ENABLED"} {
		record.Settings[setting] = os.Getenv(setting)
	}
	record.SourceDigest, err = sourceDigest()
	return err
}

func compareCommand(arguments []string) error {
	flags := flag.NewFlagSet("compare", flag.ContinueOnError)
	baselineFilename := flags.String("baseline", "", "reviewed baseline JSON")
	currentFilename := flags.String("current", "", "new benchmark JSON")
	threshold := flags.Float64("threshold", 0.15, "allowed median timing increase as a fraction")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if *baselineFilename == "" || *currentFilename == "" || *threshold < 0 || *threshold > 1 {
		return fmt.Errorf("provide -baseline and -current; threshold must be within 0..1")
	}
	baseline, err := readRecord(*baselineFilename)
	if err != nil {
		return err
	}
	current, err := readRecord(*currentFilename)
	if err != nil {
		return err
	}
	problems, err := compareRecords(baseline, current, *threshold)
	if err != nil {
		return err
	}
	timing := func(sample Sample) float64 { return sample.Nanoseconds }
	for _, name := range benchmarkNames(baseline.Benchmarks) {
		previous := medianMetric(baseline.Benchmarks[name], timing)
		next := medianMetric(current.Benchmarks[name], timing)
		fmt.Printf("%-38s %10.2f -> %10.2f ns/op  %+6.2f%%\n", name, previous, next, (next/previous-1)*100)
	}
	for _, problem := range problems {
		fmt.Fprintln(os.Stderr, problem)
	}
	if len(problems) != 0 {
		return fmt.Errorf("%d performance checks failed; investigate before replacing the baseline",
			len(problems))
	}
	fmt.Println("No timing, allocation, or memory-per-operation regression exceeded the configured limits.")
	return nil
}
