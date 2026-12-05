package lua

import (
	"errors"
	"strings"
	"testing"
)

// chainSource joins strings, numbers and values with a handler in one chain, twenty times. the
// handlers make garbage and one of the values has a finalizer, so that the instruction is left
// part of the way for each reason there is: a handler, a collection, and a finalizer that is due.
const chainSource = `local finalized = 0
	local function object(name)
		return setmetatable({name = name, filler = {name, name}}, {
			__concat = function(a, b)
				local left = type(a) == "table" and a.name or tostring(a)
				local right = type(b) == "table" and b.name or tostring(b)
				return left .. "|" .. right
			end,
			__gc = function() finalized = finalized + 1 end,
		})
	end
	local text = ""
	for round = 1, 20 do
		text = text .. "x" .. object("A") .. round .. "y" .. object("B") .. 1.5 .. round * 2 .. "end;"
	end
	return text`

func chainResult() string {
	var expected strings.Builder
	for round := 1; round <= 20; round++ {
		// joined from the right: B takes all that follows it, and A all that follows A.
		expected.WriteString("xA|" + numberOf(round) + "yB|1.5" + numberOf(round*2) + "end;")
	}
	return expected.String()
}

func numberOf(value int) string {
	text, _ := numberText(Integer(int64(value)))
	return text
}

// a chain is one instruction, and two values on one line the instruction that joins them where
// they stand.
func TestAChainOfConcatenationsIsOneInstruction(test *testing.T) {
	for source, expected := range map[string][2]int{
		`local a, b, c = ... return a .. b .. c`:                         {0, 1},
		`local a, b, c = ... return a .. b`:                              {1, 0},
		"local a, b, c = ... return a ..\n b":                            {0, 1},
		`local a, b, c = ... return a .. b .. c .. a .. b .. c .. "end"`: {0, 1},
		`local a, b, c = ... return (a .. b) .. c`:                       {2, 0},
		`local a, b, c = ... return a .. (b .. c), a .. b .. (c)`:        {0, 2},
	} {
		program, err := Compile("chain.lua", source)
		if err != nil {
			test.Fatal(err)
		}
		listing := program.Listing()
		runs := strings.Count(listing, "ConcatenateRun ")
		pairs := strings.Count(listing, "Concatenate ")
		if pairs != expected[0] || runs != expected[1] {
			test.Errorf("%s compiles to %d pairs and %d runs, expected %v:\n%s", source, pairs, runs, expected, listing)
		}
	}
}

// a chain that is left part of the way, for a handler, a collection or a finalizer, goes on
// from where it was: under every limit of memory that lets it finish, and every budget of
// instructions, the result is the one it has with no limit, or the limit's own error.
func TestAnInterruptedChainGoesOnWhereItWas(test *testing.T) {
	expected := chainResult()
	finished := 0
	for limit := uint64(40 << 10); limit < 120<<10; limit += 251 {
		state := newTestState(test)
		if err := state.SetMemoryLimit(limit); err != nil {
			test.Fatal(err)
		}
		function := compileControlSource(test, state, chainSource, nil)
		results, err := state.Call(function, nil, nil)
		switch {
		case errors.Is(err, ErrMemoryLimit):
		case err != nil:
			test.Fatalf("under a limit of %d bytes: %v", limit, err)
		default:
			finished++
			requireText(test, state, results[0], expected)
		}
		state.Close()
	}
	if finished == 0 {
		test.Fatal("no limit of memory let the chain finish")
	}
	state := newTestState(test)
	function := compileControlSource(test, state, chainSource, nil)
	finished = 0
	for budget := uint64(1); finished < 3; budget += 7 {
		if err := state.SetLimits(budget, 200); err != nil {
			test.Fatal(err)
		}
		results, err := state.Call(function, nil, nil)
		switch {
		case errors.Is(err, ErrInstructionLimit):
		case err != nil:
			test.Fatalf("with a budget of %d: %v", budget, err)
		default:
			finished++
			requireText(test, state, results[0], expected)
		}
		if budget > 1<<20 {
			test.Fatal("no budget let the chain finish")
		}
	}
}
