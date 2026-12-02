package lua

import (
	"testing"
	"unsafe"
)

// These independent candidate layouts belong to this experiment, not to a reference project.
type representationObject struct{ number int64 }

type pointerRepresentation struct {
	payload    uint64
	object     *representationObject
	descriptor uint64
}

func BenchmarkRepresentationCopy(benchmark *testing.B) {
	benchmark.Run("Handle16", func(benchmark *testing.B) {
		source, destination := make([]Value, 4096), make([]Value, 4096)
		for position := range source {
			source[position] = Integer(int64(position))
		}
		benchmark.ReportAllocs()
		benchmark.SetBytes(int64(len(source)) * int64(unsafe.Sizeof(source[0])))
		benchmark.ResetTimer()
		for iteration := 0; iteration < benchmark.N; iteration++ {
			copy(destination, source)
		}
		benchmarkValue = destination[len(destination)-1]
	})
	benchmark.Run("Pointer24", func(benchmark *testing.B) {
		source, destination := make([]pointerRepresentation, 4096), make([]pointerRepresentation, 4096)
		for position := range source {
			source[position] = pointerRepresentation{
				payload: uint64(position), descriptor: uint64(IntegerKind),
			}
		}
		benchmark.ReportAllocs()
		benchmark.SetBytes(int64(len(source)) * int64(unsafe.Sizeof(source[0])))
		benchmark.ResetTimer()
		for iteration := 0; iteration < benchmark.N; iteration++ {
			copy(destination, source)
		}
		benchmarkInteger = int64(destination[len(destination)-1].payload)
	})
}

func BenchmarkRepresentationObjectRead(benchmark *testing.B) {
	benchmark.Run("Handle16", func(benchmark *testing.B) {
		storage := arena[representationObject]{}
		values := make([]Value, 4096)
		for position := range values {
			values[position] = storage.allocate(representationObject{int64(position)}, TableKind, 1)
		}
		var total int64
		benchmark.ReportAllocs()
		benchmark.ResetTimer()
		for iteration := 0; iteration < benchmark.N; iteration++ {
			value := values[iteration&4095]
			if value.descriptor != 1<<8|uint64(TableKind) {
				benchmark.Fatal("invalid descriptor")
			}
			slot := storage.find(value)
			if slot == nil {
				benchmark.Fatal("invalid handle")
			}
			total += slot.value.number
		}
		benchmarkInteger = total
	})
	benchmark.Run("Pointer24", func(benchmark *testing.B) {
		objects := make([]representationObject, 4096)
		values := make([]pointerRepresentation, 4096)
		for position := range values {
			objects[position].number = int64(position)
			values[position] = pointerRepresentation{
				object: &objects[position], descriptor: 1<<8 | uint64(TableKind),
			}
		}
		var total int64
		benchmark.ReportAllocs()
		benchmark.ResetTimer()
		for iteration := 0; iteration < benchmark.N; iteration++ {
			value := values[iteration&4095]
			if value.descriptor != 1<<8|uint64(TableKind) || value.object == nil {
				benchmark.Fatal("invalid pointer value")
			}
			total += value.object.number
		}
		benchmarkInteger = total
	})
}
