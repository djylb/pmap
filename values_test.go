package pmap

import (
	"reflect"
	"runtime"
	"testing"
)

// Sharing node[K] must not allow a conversion that reinterprets a leaf
// using the wrong element type.
func TestValueTypeIdentity(t *testing.T) {
	if reflect.TypeFor[Map[int, int]]().ConvertibleTo(reflect.TypeFor[Map[int, *int]]()) ||
		reflect.TypeFor[Builder[int, int]]().ConvertibleTo(reflect.TypeFor[Builder[int, *int]]()) {
		t.Fatal("distinct value types have interchangeable storage")
	}
}

// Exercise splits, merges and publication with pointer-bearing values that
// survive only through the leaf arrays.
func TestLeafValues(t *testing.T) {
	type record struct {
		data []int
		link *int
	}
	const count = 4 * maxLeaf
	var b Builder[int, record]
	for i := range count {
		k := (i * 3) % count
		b.Set(k, record{data: []int{k}, link: &k})
	}
	old := b.Map()
	for k := range count {
		if k%4 != 0 {
			b.Delete(k)
		} else {
			b.Set(k, record{data: []int{-k}, link: &k})
		}
	}
	current := b.Map()
	runtime.GC()
	for k := range count {
		v, ok := old.Get(k)
		if !ok || *v.link != k || v.data[0] != k {
			t.Fatalf("old value at %d = %v, %v", k, v, ok)
		}
		v, ok = current.Get(k)
		if ok != (k%4 == 0) || ok && (*v.link != k || v.data[0] != -k) {
			t.Fatalf("current value at %d = %v, %v", k, v, ok)
		}
	}
}
