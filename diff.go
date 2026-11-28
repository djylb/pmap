package pmap

import (
	"cmp"
	"errors"
	"fmt"
	"iter"
)

// Diff yields the keys of added, removed, or changed entries in ascending
// order. equal compares the old and current values of each key present in both
// maps outside shared nodes. Shared nodes are skipped without calling equal.
// Pass an equal function that always returns false to report every common key
// outside shared nodes as changed. Diff panics if equal is nil.
func Diff[K cmp.Ordered, V any](old, current Map[K, V], equal func(old, current V) bool) iter.Seq[K] {
	return keys(DiffEntries(old, current, equal))
}

// EntryChange holds the old and current values of a changed entry. A missing
// entry has its presence flag cleared and its value set to the zero value of V.
type EntryChange[V any] struct {
	Old, Current       V
	HasOld, HasCurrent bool
}

// DiffEntries yields the key and values of each added, removed, or changed
// entry in ascending key order. It follows the same equality and shared-node
// rules as Diff.
func DiffEntries[K cmp.Ordered, V any](old, current Map[K, V], equal func(old, current V) bool) iter.Seq2[K, EntryChange[V]] {
	if equal == nil {
		panic("pmap: nil equality function")
	}
	return func(yield func(K, EntryChange[V]) bool) {
		diff(old.root, current.root, func(k K, a V, inA bool, b V, inB bool) bool {
			if inA && inB && equal(a, b) {
				return true
			}
			return yield(k, EntryChange[V]{Old: a, Current: b, HasOld: inA, HasCurrent: inB})
		})
	}
}

// MapEqual reports whether a and b contain the same keys and equal values.
// It skips shared nodes without calling equal and panics if equal is nil.
func MapEqual[K cmp.Ordered, V any](a, b Map[K, V], equal func(V, V) bool) bool {
	changes := Diff(a, b, equal)
	if a.Len() != b.Len() {
		return false
	}
	for range changes {
		return false
	}
	return true
}

// ErrContentMismatch identifies differences reported by DiffContent.
var ErrContentMismatch = errors.New("pmap: map contents differ")

// DiffContent compares a and b by content and returns nil when they match.
// The error wraps ErrContentMismatch, includes name and describes either a
// length mismatch or the first differing key in ascending order. It follows
// the equality and shared-node rules of Diff.
func DiffContent[K cmp.Ordered, V any](name string, a, b Map[K, V], equal func(V, V) bool) error {
	changes := DiffEntries(a, b, equal)
	if a.Len() != b.Len() {
		return fmt.Errorf("%w: %s: %d entries vs %d", ErrContentMismatch, name, a.Len(), b.Len())
	}
	for k, change := range changes {
		switch {
		case !change.HasCurrent:
			return fmt.Errorf("%w: %s: %v only in the first", ErrContentMismatch, name, k)
		case !change.HasOld:
			return fmt.Errorf("%w: %s: %v only in the second", ErrContentMismatch, name, k)
		default:
			return fmt.Errorf("%w: %s[%v]: %+v vs %+v", ErrContentMismatch, name, k, change.Old, change.Current)
		}
	}
	return nil
}

// cursor walks a tree in key order. Its head is either a whole subtree not
// yet opened or a single entry of a leaf, so that two cursors can step over
// a subtree both trees share without opening it.
type cursor[K cmp.Ordered, V any] struct {
	stack  []frame[K, V]
	height int // of the tree
}

type frame[K cmp.Ordered, V any] struct {
	n     *node[K, V]
	i     int // next child or entry
	depth int
}

func newCursor[K cmp.Ordered, V any](root *node[K, V]) *cursor[K, V] {
	c := &cursor[K, V]{}
	if root == nil {
		return c
	}
	for n := root; !n.leaf(); n = n.kids[0] {
		c.height++
	}
	// A frame of a stand-in parent whose one child is the root.
	c.stack = append(c.stack, frame[K, V]{n: &node[K, V]{kids: []*node[K, V]{root}}, depth: -1})
	c.settle()
	return c
}

// settle pops the frames that are done.
func (c *cursor[K, V]) settle() {
	for len(c.stack) > 0 {
		f := &c.stack[len(c.stack)-1]
		if f.n.leaf() && f.i < len(f.n.keys) || !f.n.leaf() && f.i < len(f.n.kids) {
			return
		}
		c.stack = c.stack[:len(c.stack)-1]
	}
}

func (c *cursor[K, V]) done() bool { return len(c.stack) == 0 }

// head returns the subtree at the head and its height, or nil and -1 when
// the head is an entry.
func (c *cursor[K, V]) head() (*node[K, V], int) {
	f := &c.stack[len(c.stack)-1]
	if f.n.leaf() {
		return nil, -1
	}
	return f.n.kids[f.i], c.height - f.depth - 1
}

// firstKey returns the first key of the head subtree or the current entry.
func (c *cursor[K, V]) firstKey(subtree *node[K, V]) K {
	if subtree != nil {
		return subtree.keys[0]
	}
	f := &c.stack[len(c.stack)-1]
	return f.n.keys[f.i]
}

func (c *cursor[K, V]) entry() (K, V) {
	f := &c.stack[len(c.stack)-1]
	return f.n.keys[f.i], f.n.vals[f.i]
}

// next steps over the head, entry or subtree.
func (c *cursor[K, V]) next() {
	c.stack[len(c.stack)-1].i++
	c.settle()
}

// open replaces the subtree at the head by its children or entries.
func (c *cursor[K, V]) open() {
	f := &c.stack[len(c.stack)-1]
	n, d := f.n.kids[f.i], f.depth+1
	f.i++
	c.stack = append(c.stack, frame[K, V]{n: n, depth: d})
	c.settle()
}

// diff calls fn with both entries for each key outside shared subtrees.
// It stops when fn returns false.
func diff[K cmp.Ordered, V any](a, b *node[K, V], fn func(k K, va V, inA bool, vb V, inB bool) bool) {
	if a == b {
		return
	}
	ca, cb := newCursor(a), newCursor(b)
	var zero V
	for !ca.done() && !cb.done() {
		na, ha := ca.head()
		nb, hb := cb.head()
		if na != nil && na == nb {
			ca.next()
			cb.next()
			continue
		}
		order := cmp.Compare(ca.firstKey(na), cb.firstKey(nb))
		if !openHeads(ca, cb, na, nb, ha, hb, order) && !mergeEntries(ca, cb, order, fn) {
			return
		}
	}
	ca.drain(func(k K, v V) bool { return fn(k, v, true, zero, false) })
	cb.drain(func(k K, v V) bool { return fn(k, zero, false, v, true) })
}

// openHeads opens the subtree heads needed to reach the next entry or pair.
// A later head stays unopened until the other cursor reaches its first key,
// allowing the cursors to meet at a shared subtree.
func openHeads[K cmp.Ordered, V any](a, b *cursor[K, V], na, nb *node[K, V], ha, hb, order int) bool {
	switch {
	case order < 0:
		if na == nil {
			return false
		}
		a.open()
	case order > 0:
		if nb == nil {
			return false
		}
		b.open()
	case ha > hb:
		a.open()
	case ha < hb:
		b.open()
	case na != nil:
		a.open()
		b.open()
	default:
		return false
	}
	return true
}

// mergeEntries consumes the earlier head entry, or both when keys match.
func mergeEntries[K cmp.Ordered, V any](a, b *cursor[K, V], order int, fn func(K, V, bool, V, bool) bool) bool {
	var zero V
	switch order {
	case -1:
		k, v := a.entry()
		a.next()
		return fn(k, v, true, zero, false)
	case 1:
		k, v := b.entry()
		b.next()
		return fn(k, zero, false, v, true)
	default:
		k, va := a.entry()
		_, vb := b.entry()
		a.next()
		b.next()
		return fn(k, va, true, vb, true)
	}
}

// drain yields every entry left in the cursor.
func (c *cursor[K, V]) drain(yield func(K, V) bool) {
	for !c.done() {
		if n, _ := c.head(); n != nil {
			c.open()
			continue
		}
		k, v := c.entry()
		if !yield(k, v) {
			return
		}
		c.next()
	}
}
