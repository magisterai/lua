package lua

import "testing"

var benchmarkValue Value
var benchmarkInteger int64

func BenchmarkValueIntegerRoundTrip(benchmark *testing.B) {
	benchmark.ReportAllocs()
	for iteration := 0; iteration < benchmark.N; iteration++ {
		value := Integer(int64(iteration))
		number, valid := value.Integer()
		if !valid {
			benchmark.Fatal("integer tag lost")
		}
		benchmarkInteger = number
		benchmarkValue = value
	}
}

func BenchmarkValueNumericAdd(benchmark *testing.B) {
	operands := []Value{Integer(1), Float(0.25)}
	value := Integer(0)
	benchmark.ReportAllocs()
	benchmark.ResetTimer()
	for iteration := 0; iteration < benchmark.N; iteration++ {
		var err error
		value, err = AddValues(value, operands[iteration&1])
		if err != nil {
			benchmark.Fatal(err)
		}
	}
	benchmarkValue = value
}

func BenchmarkValueCopy(benchmark *testing.B) {
	source, destination := make([]Value, 4096), make([]Value, 4096)
	for position := range source {
		source[position] = Integer(int64(position))
	}
	benchmark.SetBytes(int64(len(source) * 16))
	benchmark.ReportAllocs()
	benchmark.ResetTimer()
	for iteration := 0; iteration < benchmark.N; iteration++ {
		copy(destination, source)
	}
	benchmarkValue = destination[len(destination)-1]
}

func BenchmarkTableArrayLookup(benchmark *testing.B) {
	state := newTestState(benchmark)
	table := newTestTable(benchmark, state, 1024)
	for position := 0; position < 1024; position++ {
		requireSet(benchmark, state, table, Integer(int64(position+1)), Integer(int64(position)))
	}
	benchmark.ReportAllocs()
	benchmark.ResetTimer()
	for iteration := 0; iteration < benchmark.N; iteration++ {
		value, err := state.Get(table, Integer(int64(iteration&1023)+1))
		if err != nil {
			benchmark.Fatal(err)
		}
		benchmarkValue = value
	}
}

func BenchmarkTableFieldLookup(benchmark *testing.B) {
	state := newTestState(benchmark)
	table := newTestTable(benchmark, state, 0)
	key, err := state.String("field")
	if err != nil {
		benchmark.Fatal(err)
	}
	requireSet(benchmark, state, table, key, Integer(42))
	benchmark.ReportAllocs()
	benchmark.ResetTimer()
	for iteration := 0; iteration < benchmark.N; iteration++ {
		value, err := state.Get(table, key)
		if err != nil {
			benchmark.Fatal(err)
		}
		benchmarkValue = value
	}
}

func BenchmarkTableArrayUpdate(benchmark *testing.B) {
	state := newTestState(benchmark)
	table := newTestTable(benchmark, state, 1024)
	benchmark.ReportAllocs()
	benchmark.ResetTimer()
	for iteration := 0; iteration < benchmark.N; iteration++ {
		if err := state.Set(table, Integer(int64(iteration&1023)+1), Integer(int64(iteration))); err != nil {
			benchmark.Fatal(err)
		}
	}
}

func BenchmarkCollectionCycle(benchmark *testing.B) {
	state := newTestState(benchmark)
	root := newTestTable(benchmark, state, 1)
	retainTestValue(benchmark, state, root)
	benchmark.ReportAllocs()
	benchmark.ResetTimer()
	for iteration := 0; iteration < benchmark.N; iteration++ {
		for range 256 {
			value, err := state.NewTable(0)
			if err != nil {
				benchmark.Fatal(err)
			}
			if err := state.Set(root, Integer(1), value); err != nil {
				benchmark.Fatal(err)
			}
		}
		if _, err := state.Collect(); err != nil {
			benchmark.Fatal(err)
		}
	}
	benchmark.StopTimer()
	if state.Objects().Tables != 2 {
		benchmark.Fatal("collection retained dead tables")
	}
}
