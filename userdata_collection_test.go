package lua

import "testing"

// userdata made while the collector is in any phase, holding and held by tables, come out as
// they do without collection: what is reachable stays, and what is not is finalized once.
func TestUserdataUnderCollectionSteps(test *testing.T) {
	for _, stress := range []bool{false, true} {
		state := newTestState(test)
		state.collection.stress = stress
		finalized := 0
		wrap, err := state.NewHostFunction(func(call CallContext) (int, error) {
			userdata, err := state.NewUserdata(call.argument(0), 32, 1)
			if err != nil {
				return 0, err
			}
			if err := state.SetUserValue(userdata, 0, call.argument(1)); err != nil {
				return 0, err
			}
			if err := state.SetFinalizer(userdata, func(*State, Value) error { finalized++; return nil }); err != nil {
				return 0, err
			}
			return call.setResults(userdata)
		})
		if err != nil {
			test.Fatal(err)
		}
		environment := newTestEnvironment(test, state, Base, Debug)
		key, _ := state.String("wrap")
		requireSet(test, state, environment, key, wrap)
		program, err := Compile("userdata.lua", `local kept, total = {}, 0
			for round = 1, 200 do
				local attached = {round}
				local u = wrap(round, attached)
				debug.setmetatable(u, {__index = function(_, key) return key * 2 end, __len = function() return round end})
				total = total + u[round] + #u + debug.getuservalue(u)[1]
				if round % 10 == 0 then kept[#kept + 1] = u end
			end
			collectgarbage()
			local sum = 0
			for _, u in ipairs(kept) do sum = sum + #u + debug.getuservalue(u)[1] end
			return total, #kept, sum`)
		if err != nil {
			test.Fatal(err)
		}
		loaded, err := state.LoadWithEnvironment(program, environment)
		if err != nil {
			test.Fatal(err)
		}
		function, _ := loaded.Function(0)
		values, err := state.Call(function, nil, nil)
		if err != nil {
			test.Fatal(err)
		}
		requireResults(test, values, []Value{Integer(80400), Integer(20), Integer(4200)}, nil)
		verifyHeap(test, state)
		loaded.Close()
		collectTestState(test, state)
		collectTestState(test, state)
		if finalized != 200 || state.userdata.live != 0 {
			test.Fatalf("stress %v: %d of 200 userdata finalized, %d alive", stress, finalized, state.userdata.live)
		}
	}
}
