// Command reference compares identical source through each engine's host-call API.
// It is a separate module so reference dependencies never enter the runtime module.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/magisterai/lua/internal/benchmarks"
)

type measurement struct {
	Engine      string   `json:"engine"`
	Workload    string   `json:"workload"`
	Sample      int      `json:"sample"`
	Nanoseconds float64  `json:"nanoseconds_per_call"`
	Bytes       *float64 `json:"bytes_per_call,omitempty"`
	Allocations *float64 `json:"allocations_per_call,omitempty"`
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func fileDigest(path string) string {
	contents, err := os.ReadFile(path)
	check(err)
	digest := sha256.Sum256(contents)
	return hex.EncodeToString(digest[:])
}

func referenceRevision(root, name string) string {
	contents, err := exec.Command("git", "-C", filepath.Join(root, "refrences", name), "rev-parse", "HEAD").Output()
	check(err)
	return strings.TrimSpace(string(contents))
}

func main() {
	native := flag.String("native", "", "native reference runner")
	root := flag.String("root", "../..", "runtime project root, for reference revision metadata")
	output := flag.String("output", "", "new result file")
	count := flag.Int("count", 9, "samples per workload and engine")
	flag.Parse()
	if *native == "" || *output == "" || *count < 5 {
		panic("provide -native and -output, with at least five samples")
	}
	file, err := os.OpenFile(*output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	check(err)
	defer file.Close()
	runtime.GOMAXPROCS(1)
	directory, err := os.MkdirTemp("", "lua-reference-")
	check(err)
	defer os.RemoveAll(directory)
	executable, err := os.Executable()
	check(err)
	hostname, err := os.Hostname()
	check(err)
	nativeConfiguration, err := exec.Command(*native, "--describe").Output()
	check(err)
	encoder := json.NewEncoder(file)
	check(encoder.Encode(map[string]any{
		"version": 3, "recorded_at": time.Now().UTC().Format(time.RFC3339), "go_version": runtime.Version(),
		"system": runtime.GOOS, "architecture": runtime.GOARCH, "machine": hostname,
		"processors": 1, "repetitions": repetitions, "warmup": warmup,
		"workloads": comparisonWorkloads(),
		"samples":   *count, "go_binary_sha256": fileDigest(executable), "c_binary_sha256": fileDigest(*native),
		"native_revision":        referenceRevision(*root, "lua-c"),
		"native_configuration":   strings.TrimSpace(string(nativeConfiguration)),
		"original_go_revision":   referenceRevision(*root, "gopher-lua"),
		"shopify_go_revision":    referenceRevision(*root, "shopify-go-lua"),
		"engines":                []string{"current", "original_go", "shopify_go", "native_c"},
		"unsupported_workloads":  map[string]map[string]string{"shopify_go": shopifyUnsupported},
		"c_allocations_measured": false, "go_collection_before_sample": true,
	}))
	for _, specification := range comparisonWorkloads() {
		name := specification.Name
		current, closeCurrent := prepareCurrent(name)
		original, closeOriginal := prepareOriginal(name)
		filename := prepareNative(directory, name)
		engines := []string{"current", "original_go"}
		runners := map[string]func(){"current": current, "original_go": original}
		closeShopify := func() {}
		if shopifyUnsupported[name] == "" {
			runners["shopify_go"], closeShopify = prepareShopify(name)
			engines = append(engines, "shopify_go")
		}
		engines = append(engines, "native_c")
		for sample := 0; sample < *count; sample++ {
			for offset := 0; offset < len(engines); offset++ {
				position := enginePosition(sample, offset, len(engines))
				engine := engines[position]
				result := measurement{Engine: engine, Workload: name, Sample: sample}
				if engine == "native_c" {
					contents, err := exec.Command(*native, filename, strconv.FormatInt(expectedResult(name), 10),
						strconv.Itoa(repetitions), strconv.Itoa(warmup)).CombinedOutput()
					if err != nil {
						panic(fmt.Sprintf("native reference: %s: %v", contents, err))
					}
					result.Nanoseconds, err = strconv.ParseFloat(strings.TrimSpace(string(contents)), 64)
					check(err)
				} else {
					run := runners[engine]
					// Finish previous Go garbage before timing; normal collection remains enabled.
					runtime.GC()
					for range warmup {
						run()
					}
					var before, after runtime.MemStats
					runtime.ReadMemStats(&before)
					started := time.Now()
					for range repetitions {
						run()
					}
					result.Nanoseconds = float64(time.Since(started).Nanoseconds()) / repetitions
					runtime.ReadMemStats(&after)
					bytes := float64(after.TotalAlloc-before.TotalAlloc) / repetitions
					allocations := float64(after.Mallocs-before.Mallocs) / repetitions
					result.Bytes, result.Allocations = &bytes, &allocations
				}
				check(encoder.Encode(result))
			}
		}
		closeCurrent()
		closeOriginal()
		closeShopify()
		if reason := shopifyUnsupported[name]; reason != "" {
			fmt.Printf("Completed %s; Shopify excluded: %s.\n", name, reason)
		} else {
			fmt.Printf("Completed %s across all four engines.\n", name)
		}
	}
	check(file.Sync())
}

// Rotate through every starting position before reversing a whole cycle. Alternating direction
// on every sample would keep two of four engines from ever running first.
func enginePosition(sample, offset, count int) int {
	position := (sample + offset) % count
	if sample/count%2 != 0 {
		position = count - 1 - position
	}
	return position
}

func prepareNative(directory, name string) string {
	specification := benchmarks.Find(name)
	source := "local factory=assert(load(" + strconv.Quote(specification.Source) + ")); local run=factory(); "
	limit := strconv.Itoa(specification.Iterations)
	switch specification.Input {
	case "array", "sparse":
		key := "index"
		if specification.Input == "sparse" {
			key = "index*2"
		}
		source += "local items={}; for index=1," + limit + " do items[" + key + "]=index end; return run,items," + limit
	case "field":
		source += "return run,{field=7}," + limit
	case "host":
		source += "return run," + limit + ",increment"
	case "reentry":
		source += "return run," + limit + ",invoke"
	default:
		source += "return run," + limit
	}
	filename := filepath.Join(directory, name+".lua")
	check(os.WriteFile(filename, []byte(source), 0o644))
	return filename
}
