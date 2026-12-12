// Package pmap provides persistent ordered maps and sets with structural sharing.
//
// A Map or Set can be copied and used concurrently. An update copies the
// nodes it changes, typically a path from the root to a leaf. The zero value
// is empty. A Builder or SetBuilder can make a series of edits in place on
// nodes it owns and publish multiple immutable versions.
package pmap

import (
	"cmp"
	"iter"
)

// Map is an immutable map from K to V, ordered by key.
//
// Key order and equality follow cmp.Compare. All NaNs form a single key
// ordered before other floating-point keys, and negative and positive zero
// are equivalent. An update to an equivalent key retains the stored key.
//
// Values are stored and returned by assignment. Keep referenced data
// immutable or synchronize access to it independently.
type Map[K cmp.Ordered, V any] struct {
	_    [0]*V
	root *node[K]
}

// Len returns the number of entries.
func (m Map[K, V]) Len() int {
	if m.root == nil {
		return 0
	}
	return m.root.size
}

// Get returns the value of k, or the zero value and false when k is absent.
func (m Map[K, V]) Get(k K) (V, bool) { return get[K, V](m.root, k) }

// Has reports whether m has k.
func (m Map[K, V]) Has(k K) bool {
	_, ok := get[K, V](m.root, k)
	return ok
}

// With returns m with k mapped to v.
func (m Map[K, V]) With(k K, v V) Map[K, V] {
	root := treeSet(nil, m.root, k, v)
	return Map[K, V]{root: root}
}

// Without returns m without k; m itself when k is absent.
func (m Map[K, V]) Without(k K) Map[K, V] {
	root, removed := treeDel(nil, m.root, k, operations[V]())
	if !removed {
		return m
	}
	return Map[K, V]{root: root}
}

// All yields every entry in ascending key order.
func (m Map[K, V]) All() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m.root != nil {
			var zero K
			ascend(m.root, zero, seekAll, yield)
		}
	}
}

// Of returns a Map holding the entries of m. If m has several NaN keys,
// one of those entries is retained in unspecified order.
func Of[K cmp.Ordered, V any](m map[K]V) Map[K, V] {
	var b Builder[K, V]
	for k, v := range m {
		b.Set(k, v)
	}
	return b.Map()
}

// Keys yields every key in ascending order.
func (m Map[K, V]) Keys() iter.Seq[K] { return keys(m.All()) }

// After yields the entries with keys strictly greater than k in ascending order.
func (m Map[K, V]) After(k K) iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m.root != nil {
			ascend(m.root, k, seekAfter, yield)
		}
	}
}

// Backward yields every entry in descending key order.
func (m Map[K, V]) Backward() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m.root != nil {
			var zero K
			descend(m.root, zero, false, yield)
		}
	}
}

// Before yields the entries with keys strictly less than k in descending order.
func (m Map[K, V]) Before(k K) iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m.root != nil {
			descend(m.root, k, true, yield)
		}
	}
}

// Rank returns the number of keys strictly less than k, whether or not k
// is present.
func (m Map[K, V]) Rank(k K) int { return rank(m.root, k) }

// At returns the entry of index i in key order. It panics unless
// 0 ≤ i < Len.
func (m Map[K, V]) At(i int) (K, V) {
	if i < 0 || i >= m.Len() {
		panic("pmap: index out of range")
	}
	return at[K, V](m.root, i)
}

// Min returns the first entry in key order, or the zero values and false
// when the map is empty.
func (m Map[K, V]) Min() (K, V, bool) {
	if m.root == nil {
		var key K
		var value V
		return key, value, false
	}
	key, value := at[K, V](m.root, 0)
	return key, value, true
}

// Max returns the last entry in key order, or the zero values and false
// when the map is empty.
func (m Map[K, V]) Max() (K, V, bool) {
	if m.root == nil {
		var key K
		var value V
		return key, value, false
	}
	key, value := at[K, V](m.root, m.root.size-1)
	return key, value, true
}

// Builder accumulates edits to a Map. The zero value is ready to use.
// Call Map to publish a version, then keep editing the same Builder.
//
// A Builder must not be copied after first use. Use one goroutine at a time
// or synchronize all access, including iteration.
type Builder[K cmp.Ordered, V any] struct {
	_    [0]*V
	root *node[K]
	own  *owner
}

// NewBuilder returns a Builder that starts from base; the zero Map for an
// empty start.
func NewBuilder[K cmp.Ordered, V any](base Map[K, V]) *Builder[K, V] {
	return &Builder[K, V]{root: base.root}
}

// owner returns the Builder's owner, making one for a zero Builder so that
// it too changes its own nodes in place.
func (b *Builder[K, V]) owner() *owner {
	if b.own == nil {
		b.own = new(owner)
	}
	return b.own
}

// Set maps k to v.
func (b *Builder[K, V]) Set(k K, v V) { b.root = treeSet(b.owner(), b.root, k, v) }

// Delete removes k and reports whether it was there.
func (b *Builder[K, V]) Delete(k K) bool {
	var removed bool
	b.root, removed = treeDel(b.owner(), b.root, k, operations[V]())
	return removed
}

// Get returns the value of k, or the zero value and false when k is absent.
func (b *Builder[K, V]) Get(k K) (V, bool) { return get[K, V](b.root, k) }

// Has reports whether the builder has k.
func (b *Builder[K, V]) Has(k K) bool {
	_, ok := b.Get(k)
	return ok
}

// Len returns the number of entries.
func (b *Builder[K, V]) Len() int { return Map[K, V]{root: b.root}.Len() }

// After yields the current entries with keys strictly greater than k in
// ascending order. Each traversal starts from the current state. Keep the
// Builder unchanged until the traversal returns.
func (b *Builder[K, V]) After(k K) iter.Seq2[K, V] {
	return func(yield func(K, V) bool) { (Map[K, V]{root: b.root}).After(k)(yield) }
}

// Before yields the current entries with keys strictly less than k in
// descending order. Its traversal follows the same rules as After.
func (b *Builder[K, V]) Before(k K) iter.Seq2[K, V] {
	return func(yield func(K, V) bool) { (Map[K, V]{root: b.root}).Before(k)(yield) }
}

// All yields the current entries in ascending order. Its traversal follows
// the same rules as After.
func (b *Builder[K, V]) All() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) { (Map[K, V]{root: b.root}).All()(yield) }
}

// Backward yields the current entries in descending order. Its traversal
// follows the same rules as After.
func (b *Builder[K, V]) Backward() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) { (Map[K, V]{root: b.root}).Backward()(yield) }
}

// Keys yields the current keys in ascending order. Its traversal follows
// the same rules as After.
func (b *Builder[K, V]) Keys() iter.Seq[K] { return keys(b.All()) }

func keys[K cmp.Ordered, V any](seq iter.Seq2[K, V]) iter.Seq[K] {
	return func(yield func(K) bool) {
		for k := range seq {
			if !yield(k) {
				return
			}
		}
	}
}

// Map returns an immutable version of the current entries. Later edits
// to the Builder leave the returned Map unchanged.
func (b *Builder[K, V]) Map() Map[K, V] {
	if b.root != nil && b.own != nil {
		b.root.trim(b.own, operations[V]())
	}
	b.own = nil
	return Map[K, V]{root: b.root}
}
