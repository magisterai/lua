package lua

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"unsafe"
)

const partitionEntryCount = 2048

func partitionKeys(stride int, order string) []Value {
	keys := make([]Value, partitionEntryCount)
	for index := range keys {
		keys[index] = Integer(int64((index + 1) * stride))
	}
	switch order {
	case "Reverse":
		for index := 0; index < len(keys)/2; index++ {
			keys[index], keys[len(keys)-1-index] = keys[len(keys)-1-index], keys[index]
		}
	case "Shuffled":
		random := rand.New(rand.NewPCG(17, 31))
		random.Shuffle(len(keys), func(left, right int) { keys[left], keys[right] = keys[right], keys[left] })
	}
	return keys
}

func fillPartitionTable(test testing.TB, state *State, keys []Value) Value {
	test.Helper()
	table := newTestTable(test, state, 0)
	for _, key := range keys {
		if err := state.Set(table, key, key); err != nil {
			test.Fatal(err)
		}
	}
	return table
}

func reportPartitionStorage(benchmark *testing.B, state *State, value Value) {
	table := &state.tables.find(value).value
	storage := cap(table.array)*int(unsafe.Sizeof(Value{})) +
		cap(table.entries.slots)*int(unsafe.Sizeof(tableEntry{}))
	benchmark.ReportMetric(float64(storage), "retained-B/table")
	benchmark.ReportMetric(float64(len(table.array)), "array-slots/table")
	benchmark.ReportMetric(float64(len(table.entries.slots)), "hash-slots/table")
}

func BenchmarkTablePartitionLookup(benchmark *testing.B) {
	for _, stride := range []int{1, 2, 3, 4, 8, 64} {
		for _, order := range []string{"Ascending", "Reverse", "Shuffled"} {
			benchmark.Run(fmt.Sprintf("Stride%d/%s", stride, order), func(benchmark *testing.B) {
				state := newTestState(benchmark)
				table := fillPartitionTable(benchmark, state, partitionKeys(stride, order))
				benchmark.ReportAllocs()
				benchmark.ResetTimer()
				for iteration := 0; iteration < benchmark.N; iteration++ {
					key := Integer(int64(((iteration*941)&(partitionEntryCount-1) + 1) * stride))
					value, err := state.Get(table, key)
					if err != nil || value != key {
						benchmark.Fatal("partition lookup changed value")
					}
				}
				benchmark.StopTimer()
				reportPartitionStorage(benchmark, state, table)
			})
		}
	}
}

func BenchmarkTablePartitionBuild(benchmark *testing.B) {
	for _, stride := range []int{1, 2, 3, 4, 8, 64} {
		for _, order := range []string{"Ascending", "Reverse", "Shuffled"} {
			benchmark.Run(fmt.Sprintf("Stride%d/%s", stride, order), func(benchmark *testing.B) {
				state := newTestState(benchmark)
				keys := partitionKeys(stride, order)
				table := fillPartitionTable(benchmark, state, keys)
				collectTestState(benchmark, state)
				benchmark.ReportAllocs()
				benchmark.ResetTimer()
				for iteration := 0; iteration < benchmark.N; iteration++ {
					table = fillPartitionTable(benchmark, state, keys)
					value, err := state.Get(table, keys[len(keys)-1])
					if err != nil || value != keys[len(keys)-1] {
						benchmark.Fatal("partition construction changed value")
					}
					collectTestState(benchmark, state)
				}
				benchmark.StopTimer()
				table = fillPartitionTable(benchmark, state, keys)
				reportPartitionStorage(benchmark, state, table)
			})
		}
	}
}

func BenchmarkTableTraversal(benchmark *testing.B) {
	for _, stride := range []int{1, 2, 64} {
		benchmark.Run(fmt.Sprintf("Stride%d", stride), func(benchmark *testing.B) {
			state := newTestState(benchmark)
			table := fillPartitionTable(benchmark, state, partitionKeys(stride, "Shuffled"))
			benchmark.ReportAllocs()
			benchmark.ResetTimer()
			for iteration := 0; iteration < benchmark.N; iteration++ {
				key, count, total := Nil(), 0, int64(0)
				for {
					next, value, found, err := state.Next(table, key)
					if err != nil {
						benchmark.Fatal(err)
					}
					if !found {
						break
					}
					integer, _ := value.Integer()
					key, count, total = next, count+1, total+integer
				}
				if count != partitionEntryCount || total != int64(stride*partitionEntryCount*(partitionEntryCount+1)/2) {
					benchmark.Fatal("traversal changed entries")
				}
			}
		})
	}
}

func BenchmarkTablePartitionMixed(benchmark *testing.B) {
	for _, name := range []string{"ArrayFirst", "ArrayLast", "HashOnly"} {
		benchmark.Run(name, func(benchmark *testing.B) {
			state := newTestState(benchmark)
			keys := []Value{Integer(-1), Integer(-2), Integer(-3), Integer(-4), Integer(-5)}
			switch name {
			case "ArrayFirst":
				keys = append([]Value{Integer(1)}, keys...)
			case "ArrayLast":
				keys = append(keys, Integer(1))
			case "HashOnly":
				keys = append(keys, Integer(-6))
			}
			fillPartitionTable(benchmark, state, keys)
			collectTestState(benchmark, state)
			benchmark.ReportAllocs()
			benchmark.ResetTimer()
			for iteration := 0; iteration < benchmark.N; iteration++ {
				table := fillPartitionTable(benchmark, state, keys)
				value, err := state.Get(table, keys[len(keys)-1])
				if err != nil || value != keys[len(keys)-1] {
					benchmark.Fatal("mixed table lost its value")
				}
				collectTestState(benchmark, state)
			}
			benchmark.StopTimer()
			table := fillPartitionTable(benchmark, state, keys)
			reportPartitionStorage(benchmark, state, table)
		})
	}
}
