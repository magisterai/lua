package lua

import "errors"

var ErrStringExpected = errors.New("string value required")

// resolveSlot is the checked boundary for typed object access. Its pointer is
// stable across allocation. Collection can invalidate an unrooted object; callers
// must establish a live root before retaining it across a collecting callback.
// A nil result is classified by objectError outside the successful access path.
func resolveSlot[Object any](state *State, storage *arena[Object], value Value, kind Kind) *arenaSlot[Object] {
	if state.closed || value.descriptor != state.owner<<8|uint64(kind) {
		return nil
	}
	return storage.find(value)
}

func (state *State) objectError(value Value, typeError error) error {
	// Invalid handles remain distinct from valid values of the wrong type.
	if err := state.validate(value); err != nil {
		return err
	}
	return typeError
}
