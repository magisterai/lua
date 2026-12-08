package lua

import (
	"math"
	"math/rand/v2"
	"testing"
)

type arenaModel struct {
	test    *testing.T
	storage arena[stringObject]
	// live has the text of every object that should be there, and gone every handle that was
	// released, which must never be found again.
	live map[Value]string
	gone []Value
}

func (model *arenaModel) allocate(text string) Value {
	value := model.storage.allocate(stringObject{text: text}, StringKind, 1)
	if _, taken := model.live[value]; taken {
		model.test.Fatalf("handle %v given out twice", value)
	}
	model.live[value] = text
	return value
}

// sweep marks the objects keep chooses and sweeps in steps of the sizes step returns.
func (model *arenaModel) sweep(keep func(Value) bool, step func() uint32) {
	test, storage := model.test, &model.storage
	kept := map[Value]string{}
	for value, text := range model.live {
		if keep(value) {
			kept[value] = text
			if !storage.mark(value) || storage.mark(value) || !storage.markedAt(value.index()) {
				test.Fatal("a mark was not set once")
			}
		}
	}
	released := 0
	for position := storage.count; position != 0; {
		var freed int
		position, freed = storage.sweepDown(position, step(), func(object *stringObject) {
			if object.text == "" {
				test.Fatal("a slot was released twice")
			}
		})
		released += freed
	}
	if released != len(model.live)-len(kept) {
		test.Fatalf("%d released, want %d", released, len(model.live)-len(kept))
	}
	for value := range model.live {
		if _, stays := kept[value]; !stays {
			model.gone = append(model.gone, value)
		}
	}
	model.live = kept
	model.check()
}

func (model *arenaModel) check() {
	test, storage := model.test, &model.storage
	if storage.live != len(model.live) {
		test.Fatalf("%d live, want %d", storage.live, len(model.live))
	}
	for value, text := range model.live {
		slot := storage.find(value)
		if slot == nil || slot.value.text != text {
			test.Fatalf("object %q lost", text)
		}
		if storage.markedAt(value.index()) {
			test.Fatalf("object %q left marked", text)
		}
	}
	for _, value := range model.gone {
		if _, bit := storage.locate(value); bit != 0 || storage.mark(value) {
			test.Fatalf("released handle %v found", value)
		}
	}
	held := 0
	for index, object := range storage.held {
		if held++; storage.at(index).value != *object || object.text == "" {
			test.Fatalf("slot %d yielded wrongly", index)
		}
	}
	if held != len(model.live) {
		test.Fatalf("%d objects yielded, want %d", held, len(model.live))
	}
}

func TestArenaSweepAgainstModel(test *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	model := &arenaModel{test: test, live: map[Value]string{}}
	for round := range 200 {
		for range random.IntN(300) {
			model.allocate("object")
		}
		model.check()
		share := random.IntN(5)
		model.sweep(func(Value) bool { return random.IntN(4) < share }, func() uint32 {
			return uint32(1 + random.IntN(1+round))
		})
		if random.IntN(3) == 0 {
			model.storage.trim()
			model.check()
		}
	}
}

// what is freed is given out from the low end, so that the high end empties and is let go of.
func TestArenaLetsGoOfItsHighEnd(test *testing.T) {
	model := &arenaModel{test: test, live: map[Value]string{}}
	var low []Value
	for index := range 10_000 {
		if value := model.allocate("first"); index < 40 {
			low = append(low, value)
		}
	}
	stays := func(value Value) bool { return value.index() < 40 }
	whole := func() uint32 { return math.MaxUint32 }
	model.sweep(stays, whole)
	for range 20 {
		if value := model.allocate("second"); value.index() >= 64 {
			test.Fatalf("slot %d given out with lower ones free", value.index())
		}
	}
	// two chunks are in use, and one more is kept.
	if trimmed := model.storage.trim(); trimmed != 96 || len(model.storage.chunks) != 3 ||
		len(model.storage.free) != 36 {
		test.Fatalf("%d slots kept, %d free", trimmed, len(model.storage.free))
	}
	model.check()
	// the chunks are made again, and no handle to what they held before is taken for a new one.
	for range 20_000 {
		model.allocate("third")
	}
	model.check()
	model.sweep(stays, whole)
	for _, value := range low {
		if slot := model.storage.find(value); slot == nil || slot.value.text != "first" {
			test.Fatal("an object at the low end was lost")
		}
	}
}

// a slot whose generations are used up is never given out again, and keeps its chunk.
func TestArenaRetiresASlot(test *testing.T) {
	model := &arenaModel{test: test, live: map[Value]string{}}
	for range 100 {
		model.allocate("object")
	}
	none := func(Value) bool { return false }
	whole := func() uint32 { return math.MaxUint32 }
	model.sweep(none, whole)
	model.storage.at(70).generation = math.MaxUint32
	for range 100 {
		model.allocate("object")
	}
	model.sweep(none, whole)
	for range 500 {
		if value := model.allocate("object"); value.index() == 70 {
			test.Fatal("a slot with no generation left was given out")
		}
	}
	model.sweep(none, whole)
	if trimmed := model.storage.trim(); trimmed != 96 {
		test.Fatalf("%d slots kept, want the chunk of the retired slot to be the last", trimmed)
	}
	for range 500 {
		if value := model.allocate("object"); value.index() == 70 {
			test.Fatal("a slot with no generation left was given out")
		}
	}
	model.check()
}

// a state that held many objects for a while gives the room for them back: a collection frees
// their slots, and the cycle after it finds the chunks of those slots still empty.
func TestStateShrinksAfterAPeak(test *testing.T) {
	state := newTestState(test)
	environment := newTestEnvironment(test, state, Base, Coroutine)
	program, err := Compile("peak.lua", `do
			local tables, strings, functions, threads = {}, {}, {}, {}
			for index = 1, 20000 do
				tables[index], strings[index] = {index}, "peak " .. index
				functions[index] = function() return index end
				threads[index] = coroutine.create(functions[index])
			end
		end
		collectgarbage()
		local last
		for index = 1, 20000 do
			last = {index, "after " .. index % 7, function() return index end, coroutine.create(print)}
		end
		return last[1]`)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(loaded.Close)
	function, err := loaded.Function(0)
	if err != nil {
		test.Fatal(err)
	}
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Integer(20000)}, err)
	verifyHeap(test, state)
	for kind, count := range map[string]uint32{
		"tables": state.tables.count, "strings": state.strings.count, "functions": state.functions.count,
		"coroutines": state.coroutines.count,
	} {
		if count > 4000 {
			test.Errorf("%d slots of %s kept after a peak of 20,000", count, kind)
		}
	}
}
