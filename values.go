package pmap

import "unsafe"

// A leaf's values are a parallel array with the same length and capacity
// as its keys. Keep the backing pointer here so the tree can be shared by
// all V for a given K. Map and Builder carry V even in their representation
// to prevent conversions between maps with different value types.
//
// Only view an array with the V that allocated it. All allocations, copies
// and clears use typed slices, preserving GC pointer maps and write barriers.
// No pointers are converted to integers, including for zero-sized values.
type valueArray struct {
	data unsafe.Pointer
}

func view[V any](a valueArray, n int) []V {
	return unsafe.Slice((*V)(a.data), n) //nolint:gosec // The leaf owns a []V with capacity at least n, as described above.
}

type valueOps struct {
	clone func(valueArray, int, int, int) valueArray
	move  func(dst valueArray, to int, src valueArray, from, count int)
}

func operations[V any]() valueOps {
	return valueOps{clone: clone[V], move: move[V]}
}

func arrayOf[V any](values []V) valueArray {
	return valueArray{unsafe.Pointer(unsafe.SliceData(values))} //nolint:gosec // Keep the typed array live without boxing its slice header.
}

func clone[V any](src valueArray, from, count, capacity int) valueArray {
	values := make([]V, capacity)
	copy(values, view[V](src, from+count)[from:])
	return arrayOf(values)
}

// A nil source clears vacated slots in a builder's array.
func move[V any](dst valueArray, to int, src valueArray, from, count int) {
	target := view[V](dst, to+count)[to:]
	if src.data == nil {
		clear(target)
		return
	}
	copy(target, view[V](src, from+count)[from:])
}

// A slot identifies a value without passing it through the tree algorithms.
type slot struct {
	array valueArray
	index int
}

func value[V any](s slot) V {
	if s.array.data == nil {
		var zero V
		return zero
	}
	return view[V](s.array, s.index+1)[s.index]
}
