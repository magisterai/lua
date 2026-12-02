package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type Sample struct {
	Nanoseconds float64            `json:"nanoseconds"`
	Bytes       float64            `json:"bytes"`
	Allocations float64            `json:"allocations"`
	Metrics     map[string]float64 `json:"metrics,omitempty"`
}

type Record struct {
	Version         int                 `json:"version"`
	RecordedAt      string              `json:"recorded_at"`
	GoVersion       string              `json:"go_version"`
	OperatingSystem string              `json:"operating_system"`
	Architecture    string              `json:"architecture"`
	CPU             string              `json:"cpu"`
	Machine         string              `json:"machine"`
	Processors      int                 `json:"processors"`
	Pattern         string              `json:"pattern"`
	Duration        string              `json:"duration"`
	SourceDigest    string              `json:"source_digest"`
	Settings        map[string]string   `json:"settings"`
	Benchmarks      map[string][]Sample `json:"benchmarks"`
}

var processorSuffix = regexp.MustCompile(`-\d+$`)

func parseBenchmarks(contents string) (Record, error) {
	record := Record{Benchmarks: make(map[string][]Sample)}
	scanner := bufio.NewScanner(strings.NewReader(contents))
	for scanner.Scan() {
		line := scanner.Text()
		for prefix, target := range map[string]*string{
			"goos:": &record.OperatingSystem, "goarch:": &record.Architecture, "cpu:": &record.CPU,
		} {
			if strings.HasPrefix(line, prefix) {
				*target = strings.TrimSpace(strings.TrimPrefix(line, prefix))
			}
		}
		if !strings.HasPrefix(line, "Benchmark") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 8 {
			return record, fmt.Errorf("incomplete benchmark line: %s", line)
		}
		if iterations, err := strconv.ParseUint(fields[1], 10, 64); err != nil || iterations == 0 {
			return record, fmt.Errorf("invalid iteration count: %s", line)
		}
		metrics := make(map[string]float64)
		for position := 2; position+1 < len(fields); position += 2 {
			value, err := strconv.ParseFloat(fields[position], 64)
			if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
				return record, fmt.Errorf("invalid benchmark metric: %s", line)
			}
			metrics[fields[position+1]] = value
		}
		_, hasBytes := metrics["B/op"]
		_, hasAllocations := metrics["allocs/op"]
		if metrics["ns/op"] <= 0 || !hasBytes || !hasAllocations {
			return record, fmt.Errorf("required benchmark metrics missing: %s", line)
		}
		name := processorSuffix.ReplaceAllString(fields[0], "")
		sample := Sample{
			Nanoseconds: metrics["ns/op"], Bytes: metrics["B/op"], Allocations: metrics["allocs/op"],
		}
		delete(metrics, "ns/op")
		delete(metrics, "B/op")
		delete(metrics, "allocs/op")
		if len(metrics) != 0 {
			sample.Metrics = metrics
		}
		record.Benchmarks[name] = append(record.Benchmarks[name], sample)
	}
	if err := scanner.Err(); err != nil {
		return record, err
	}
	missingPlatform := record.OperatingSystem == "" || record.Architecture == "" || record.CPU == ""
	if len(record.Benchmarks) == 0 || missingPlatform {
		return record, fmt.Errorf("benchmark output or machine metadata missing")
	}
	return record, nil
}

func sourceDigest() (string, error) {
	var filenames []string
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != "." && (strings.HasPrefix(entry.Name(), ".") ||
				entry.Name() == "refrences" || entry.Name() == "performance") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") || strings.HasSuffix(path, ".lua") || path == "go.mod" {
			filenames = append(filenames, path)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(filenames)
	digest := sha256.New()
	for _, filename := range filenames {
		contents, err := os.ReadFile(filename)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(digest, "%s\x00%d\x00", filename, len(contents))
		digest.Write(contents)
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func writeRecord(filename string, record Record) error {
	return writeJSON(filename, record)
}

func writeJSON(filename string, value any) error {
	contents, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, writeError := file.Write(append(contents, '\n'))
	closeError := file.Close()
	if writeError != nil {
		return writeError
	}
	return closeError
}

func readRecord(filename string) (Record, error) {
	contents, err := os.ReadFile(filename)
	if err != nil {
		return Record{}, err
	}
	var record Record
	if err := json.Unmarshal(contents, &record); err != nil {
		return record, err
	}
	return record, nil
}
