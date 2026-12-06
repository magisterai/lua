package lua

import "errors"

// a userdata is a value of the host's that a script holds and cannot look into. a full userdata
// is an object: it has a metatable of its own, through which the host gives it methods, as many
// user values as the host asked for, where it keeps Lua values alive with it, and it can be
// finalized. a light userdata is a number with the type "userdata" and nothing more.
type userdataObject struct {
	value     any
	metatable Value
	// userValues are Lua values that live as long as the userdata does.
	userValues []Value
	// bytes is what the host said the value stands for, charged to the memory limit.
	bytes int
	// the finalizer is registered and run as a table's is.
	finalizer        Finalizer
	finalizerOrder   uint64
	finalizerTracked bool
	scripted         bool
}

var (
	ErrUserdataExpected = errors.New("userdata value required")
	ErrNoUserValue      = errors.New("userdata has no such user value")
)

const (
	// maximumUserdataBytes bounds what one userdata may be said to stand for.
	maximumUserdataBytes = 1 << 40
	// maximumUserValues is the reference's limit on the user values of one userdata.
	maximumUserValues = 1<<16 - 1
	userValueBytes    = 16
)

// NewUserdata makes a full userdata holding value. The runtime cannot see inside a Go value, so
// bytes says how much memory it stands for, which is charged to the memory limit until the
// userdata is collected. userValues is how many Lua values the userdata keeps alive with it,
// each nil until SetUserValue sets it; most have none. Give the userdata a metatable with
// SetMetatable, and to be told when it is collected a finalizer with SetFinalizer or a __gc field
// in its metatable.
func (state *State) NewUserdata(value any, bytes, userValues int) (Value, error) {
	if state.closed {
		return Nil(), ErrClosedState
	}
	if bytes < 0 || uint64(bytes) > maximumUserdataBytes {
		return Nil(), errors.New("userdata size outside the limit")
	}
	if userValues < 0 || userValues > maximumUserValues {
		return Nil(), errors.New("user value count outside the limit")
	}
	bytes += userValues * userValueBytes
	if err := state.reserveForHost(userdataOverheadBytes + bytes); err != nil {
		return Nil(), err
	}
	state.charge(userdataOverheadBytes + bytes)
	object := userdataObject{value: value, bytes: bytes}
	if userValues != 0 {
		object.userValues = make([]Value, userValues)
	}
	userdata := state.userdata.allocate(object, UserdataKind, state.owner)
	state.born(userdata)
	return state.hold(userdata), nil
}

func (state *State) userdataOf(value Value) (*userdataObject, error) {
	slot := resolveSlot(state, &state.userdata, value, UserdataKind)
	if slot == nil {
		return nil, state.objectError(value, ErrUserdataExpected)
	}
	return &slot.value, nil
}

// Userdata returns what a full userdata holds. It reports false for any other value.
func (state *State) Userdata(value Value) (any, bool) {
	slot := resolveSlot(state, &state.userdata, value, UserdataKind)
	if slot == nil {
		return nil, false
	}
	return slot.value.value, true
}

// UserValue returns one of the Lua values kept with a full userdata, counted from zero. It is
// nil until one is set, and ErrNoUserValue when the userdata was made with fewer.
func (state *State) UserValue(userdata Value, index int) (Value, error) {
	object, err := state.userdataOf(userdata)
	if err != nil {
		return Nil(), err
	}
	if index < 0 || index >= len(object.userValues) {
		return Nil(), ErrNoUserValue
	}
	return object.userValues[index], nil
}

// SetUserValue keeps a Lua value alive for as long as a full userdata lives, in one of the
// places the userdata was made with.
func (state *State) SetUserValue(userdata Value, index int, value Value) error {
	object, err := state.userdataOf(userdata)
	if err != nil {
		return err
	}
	if index < 0 || index >= len(object.userValues) {
		return ErrNoUserValue
	}
	if err := state.validate(value); err != nil {
		return err
	}
	object.userValues[index] = value
	if state.thread.marking {
		state.barrier(value)
	}
	return nil
}

// LightUserdata is a userdata that is only a number the host chooses: it has no object, no
// metatable of its own and nothing to collect. Two with the same number are equal.
func LightUserdata(number uint64) Value {
	return Value{payload: number, descriptor: uint64(LightUserdataKind)}
}

// LightUserdata returns the number of a light userdata.
func (value Value) LightUserdata() (uint64, bool) {
	return value.payload, value.Kind() == LightUserdataKind
}
