package lua

import (
	"runtime"
	"testing"
	"unsafe"
)

// Scalars point at static type sentinels; objects point at a header carrying their kind.
// The payload is scalar bits or the owning state identity. There is no unsafe pointer tagging.
// This Go-owned prototype does not implement weak tables, explicit release, or stale-handle rejection.
type compactPointerObject struct {
	kind   Kind
	number int64
}

type compactPointerValue struct {
	payload uint64
	object  *compactPointerObject
}

var compactScalarSentinels = [4]compactPointerObject{
	{kind: NilKind}, {kind: BooleanKind}, {kind: IntegerKind}, {kind: FloatKind},
}

func BenchmarkRepresentationPointer16(benchmark *testing.B) {
	if unsafe.Sizeof(compactPointerValue{}) != 16 {
		benchmark.Fatal("unexpected pointer value size")
	}
	benchmark.Run("Copy", func(benchmark *testing.B) {
		source, destination := make([]compactPointerValue, 4096), make([]compactPointerValue, 4096)
		for index := range source {
			source[index] = compactPointerValue{uint64(index), &compactScalarSentinels[IntegerKind]}
		}
		benchmark.ReportAllocs()
		benchmark.SetBytes(int64(len(source)) * 16)
		benchmark.ResetTimer()
		for iteration := 0; iteration < benchmark.N; iteration++ {
			copy(destination, source)
		}
		benchmarkInteger = int64(destination[len(destination)-1].payload)
	})
	benchmark.Run("ObjectRead", func(benchmark *testing.B) {
		objects := make([]compactPointerObject, 4096)
		values := make([]compactPointerValue, 4096)
		for index := range values {
			objects[index] = compactPointerObject{TableKind, int64(index)}
			values[index] = compactPointerValue{1, &objects[index]}
		}
		var total int64
		benchmark.ReportAllocs()
		benchmark.ResetTimer()
		for iteration := 0; iteration < benchmark.N; iteration++ {
			value := values[iteration&4095]
			if value.payload != 1 || value.object == nil || value.object.kind != TableKind {
				benchmark.Fatal("invalid pointer value")
			}
			total += value.object.number
		}
		benchmarkInteger = total
	})
}

// A separate whole-GC measurement makes pointer scanning visible without conflating it
// with copy bandwidth. These include the fixed cost of runtime.GC, not just scan time.
func BenchmarkRepresentationScalarGC(benchmark *testing.B) {
	benchmark.Run("Handle16", func(benchmark *testing.B) {
		values := make([]Value, 1<<20)
		for index := range values {
			values[index] = Integer(int64(index))
		}
		benchmark.ResetTimer()
		for iteration := 0; iteration < benchmark.N; iteration++ {
			runtime.GC()
		}
		runtime.KeepAlive(values)
	})
	benchmark.Run("Pointer16", func(benchmark *testing.B) {
		values := make([]compactPointerValue, 1<<20)
		for index := range values {
			values[index] = compactPointerValue{uint64(index), &compactScalarSentinels[IntegerKind]}
		}
		benchmark.ResetTimer()
		for iteration := 0; iteration < benchmark.N; iteration++ {
			runtime.GC()
		}
		runtime.KeepAlive(values)
	})
}
