package lua

// baseCollectGarbage is collectgarbage. the options and their results are C Lua's. the mode is
// only a name here, because there is one collector, but in generational mode a step is a whole
// collection: that is what a program can observe of the reference's young collections.
func baseCollectGarbage(call CallContext) (int, error) {
	state := call.thread.State
	option, err := call.OptionalString(0, "collect")
	if err != nil {
		return 0, err
	}
	// inside a finalizer a collection is under way and, as in C Lua, every option fails.
	failed := state.collection.running
	switch option {
	case "collect":
		if failed {
			break
		}
		state.collectFromScript()
		return call.setResults(Integer(0))
	case "count":
		if failed {
			break
		}
		return call.setResults(Float(float64(state.memoryUsed) / 1024))
	case "step":
		size, err := call.OptionalInteger(1, 0)
		if err != nil {
			return 0, err
		}
		if failed {
			break
		}
		if state.collection.generational {
			state.collectFromScript()
			return call.setResults(Boolean(false))
		}
		return call.setResults(Boolean(state.manualStep(size)))
	case "isrunning":
		if failed {
			break
		}
		return call.setResults(Boolean(state.collection.automatic))
	case "stop", "restart":
		if failed {
			break
		}
		state.collection.automatic = option == "restart"
		return call.setResults(Integer(0))
	case "incremental", "generational":
		if failed {
			break
		}
		previous := "incremental"
		if state.collection.generational {
			previous = "generational"
		}
		state.collection.generational = option == "generational"
		return call.setResults(state.intern(previous))
	case "param":
		name, err := call.StringArgument(1)
		if err != nil {
			return 0, err
		}
		parameter, known := collectionParameterNames[name]
		if !known {
			return 0, call.ArgumentError(1, "invalid option '"+name+"'")
		}
		value, err := call.OptionalInteger(2, -1)
		if err != nil {
			return 0, err
		}
		if failed {
			return call.setResults(Integer(-1))
		}
		previous := state.collectionParameter(parameter)
		// the reference takes the value as a C int: the low 32 bits, and nothing if negative.
		if narrowed := int32(value); narrowed >= 0 {
			state.setCollectionParameter(parameter, uint32(narrowed))
		}
		return call.setResults(Integer(previous))
	default:
		return 0, call.ArgumentError(0, "invalid option '"+option+"'")
	}
	return call.setResults(Nil())
}

// collectFromScript is a full collection asked for by a script. what it finalized stays owed to
// the host's next Collect.
func (state *State) collectFromScript() {
	stats, _ := state.Collect()
	state.collection.deferred.Finalized += stats.Finalized
	for _, warning := range stats.Warnings {
		if len(state.collection.deferred.Warnings) < maximumDeferredWarnings {
			state.collection.deferred.Warnings = append(state.collection.deferred.Warnings, warning)
		}
	}
}
