package lua

import (
	"errors"
	"runtime"
	"testing"
)

func TestPackIsBounded(test *testing.T) {
	state := limitedState(test, 1<<20)
	run := func(source string) error {
		_, err := state.Call(librarySource(test, state, source), nil, nil)
		return err
	}
	// a size is refused before go is asked for the bytes, whether it is past the limit on any
	// string or only past this state's memory limit.
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	err := run(`local ok, message = pcall(string.pack, "c2000000000", "")
		assert(not ok and message == "not enough memory", message)`)
	if err != nil {
		test.Fatalf("a result beyond the string limit must be an ordinary error: %v", err)
	}
	if err := run(`return string.pack("c999999999 c999999999", "", "")`); !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit", err)
	}
	if runtime.ReadMemStats(&after); after.TotalAlloc-before.TotalAlloc > 1<<28 {
		test.Fatalf("%d bytes allocated for a result that was refused", after.TotalAlloc-before.TotalAlloc)
	}
	if err := run(`return string.pack("c4000000", "")`); !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit", err)
	}
}

// each source does little in lua and much in the library, so only the library's own charges
// can exhaust the budget.
func TestPackWorkIsBudgeted(test *testing.T) {
	sources := map[string]string{
		"packing":        `local format = ("x"):rep(1000000); for _ = 1, 3 do string.pack(format) end`,
		"unpacking":      `local format = ("x"):rep(1000000); for _ = 1, 3 do string.unpack(format, format) end`,
		"a long string":  `local data = ("a"):rep(10000000) .. "\0"; for _ = 1, 20 do string.unpack("z", data) end`,
		"measuring":      `local format = ("b"):rep(1000000); for _ = 1, 200 do string.packsize(format) end`,
		"a counted text": `local data = string.pack("s", ("a"):rep(10000000)); for _ = 1, 20 do string.unpack("s", data) end`,
	}
	for name, source := range sources {
		test.Run(name, func(test *testing.T) {
			state := newTestState(test)
			if err := state.SetLimits(2_000_000, 100); err != nil {
				test.Fatal(err)
			}
			if _, err := state.Call(librarySource(test, state, source), nil, nil); !errors.Is(err, ErrInstructionLimit) {
				test.Fatalf("error %v, want the instruction limit", err)
			}
		})
	}
}

func TestPackUnderCollection(test *testing.T) {
	state := newTestState(test)
	state.collection.stress = true
	function := librarySource(test, state, `local out = {}
		for round = 1, 150 do
			local packed = string.pack("<i4 z s2 d c4", round, "z" .. round, "s" .. round, round / 2, "pad")
			local a, b, c, d, e, position = string.unpack("<i4 z s2 d c4", packed)
			out[#out + 1] = a .. b .. c .. d .. e:sub(1, 3) .. position
		end
		return #out, out[150]`)
	values, err := state.Call(function, nil, nil)
	if err != nil || values[0] != Integer(150) {
		test.Fatalf("%v: %v", values, err)
	}
	if text, _ := state.Text(values[1]); text != "150z150s15075.0pad28" {
		test.Fatalf("got %q", text)
	}
	verifyHeap(test, state)
}
