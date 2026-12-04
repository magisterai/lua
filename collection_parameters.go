package lua

import (
	"math"
	"math/bits"
)

// the collector's parameters are C Lua's, with its defaults and its encoding: each is kept as a
// floating-point byte, so what a program reads back is the reference's rounding of what it set.
type collectionParameter int

const (
	parameterMinorMultiplier collectionParameter = iota
	parameterMajorMinor
	parameterMinorMajor
	parameterPause
	parameterStepMultiplier
	parameterStepSize
	parameterCount
)

var collectionParameterNames = map[string]collectionParameter{
	"minormul": parameterMinorMultiplier, "majorminor": parameterMajorMinor, "minormajor": parameterMinorMajor,
	"pause": parameterPause, "stepmul": parameterStepMultiplier, "stepsize": parameterStepSize,
}

var defaultCollectionParameters = [parameterCount]uint32{20, 50, 70, 250, 200, 9600}

// encodeParameter packs a percentage as (eeeexxxx): 1xxxx * 2^(eeee-8) when eeee is not zero,
// and xxxx * 2^-7 otherwise.
func encodeParameter(percent uint32) uint8 {
	if uint64(percent) >= (0x1F<<(0xF-7-1))*100 {
		return 0xFF
	}
	scaled := (percent*128 + 99) / 100
	if scaled < 0x10 {
		return uint8(scaled)
	}
	shift := uint32(bits.Len32(scaled)) - 5
	return uint8((scaled>>shift - 0x10) | (shift+1)<<4)
}

// applyParameter multiplies by an encoded percentage, saturating.
func applyParameter(encoded uint8, value int64) int64 {
	mantissa, exponent := int64(encoded&0xF), int(encoded>>4)
	if exponent > 0 {
		exponent--
		mantissa += 0x10
	}
	exponent -= 7
	switch {
	case exponent >= 0 && value < (math.MaxInt64/0x1F)>>exponent:
		return value * mantissa << exponent
	case exponent >= 0:
		return math.MaxInt64
	case value < math.MaxInt64/0x1F:
		return value * mantissa >> -exponent
	case value>>-exponent < math.MaxInt64/0x1F:
		return (value >> -exponent) * mantissa
	}
	return math.MaxInt64
}

func (state *State) collectionParameter(parameter collectionParameter) int64 {
	return applyParameter(state.collection.parameters[parameter], 100)
}

// setCollectionParameter stores a parameter and recomputes the pacing that depends on it. the
// three parameters of generational mode are kept and have no effect: there is one collector.
func (state *State) setCollectionParameter(parameter collectionParameter, percent uint32) {
	cycle := &state.collection
	cycle.parameters[parameter] = encodeParameter(percent)
	cycle.stepBytes = uint64(state.collectionParameter(parameterStepSize))
	// one unit of work is a slot marked or swept. the reference counts the same way, in words.
	work := applyParameter(cycle.parameters[parameterStepMultiplier], int64(cycle.stepBytes/8))
	cycle.stepWork = int(min(work, math.MaxInt32))
}

func (state *State) resetCollectionParameters() {
	for parameter, percent := range defaultCollectionParameters {
		state.setCollectionParameter(collectionParameter(parameter), percent)
	}
}

// pauseThreshold is the charge at which the next cycle starts, given what survived the last.
func (state *State) pauseThreshold() uint64 {
	threshold := uint64(applyParameter(state.collection.parameters[parameterPause], int64(state.memoryUsed)))
	threshold = max(minimumThreshold, threshold)
	if state.memoryLimit != 0 {
		// start early enough that a cycle can finish before the limit is reached.
		threshold = min(threshold, max(state.memoryUsed, state.memoryLimit/2))
	}
	return threshold
}

// manualStep is collectgarbage("step", size). a positive size counts as that many bytes
// allocated, and the collector works only if that brings a step due; otherwise one step runs
// whatever the pacing says, even with collection stopped. it reports a cycle finished.
func (state *State) manualStep(size int64) bool {
	cycle := &state.collection
	if size > 0 {
		cycle.threshold -= min(uint64(size), cycle.threshold)
		if state.memoryUsed < cycle.threshold {
			return false
		}
	}
	state.step()
	return cycle.phase == collectionPaused
}
