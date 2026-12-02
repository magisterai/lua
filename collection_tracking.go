package lua

// Tracking lists are weak handles, not roots. Only specialized phases visit these lists;
// the full collector still marks and sweeps every occupied arena slot.
func (state *State) compactTrackedTables() {
	weak := state.weakTables[:0]
	for _, value := range state.weakTables {
		if slot := state.tables.find(value); slot != nil {
			if slot.value.weakKeys || slot.value.weakValues {
				weak = append(weak, value)
			} else {
				slot.value.weakTracked = false
			}
		}
	}
	state.weakTables = weak
	finalizers := state.finalizerTables[:0]
	for _, value := range state.finalizerTables {
		if slot := state.tables.find(value); slot != nil {
			if slot.value.finalizer != nil {
				finalizers = append(finalizers, value)
			} else {
				slot.value.finalizerTracked = false
			}
		}
	}
	state.finalizerTables = finalizers
}
