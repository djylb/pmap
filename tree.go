package pmap

import (
	"cmp"
	"slices"
)

// The shared core of Map and Set: a persistent B+ tree. Leaves hold the
// entries in key order; an inner node holds its children with the least key
// and the entry count of each subtree below it. An update copies the path
// from the root to the changed leaf and shares every other node; a Builder
// changes the nodes it owns in place.

const (
	maxLeaf  = 32 // entries in a leaf
	maxInner = 32 // children of an inner node
	// A node with fewer than its max/minDiv entries is merged with or
	// refilled from a sibling, so that the tree stays dense after deletes.
	minDiv = 4
)

type node[K cmp.Ordered] struct {
	owner *owner
	keys  []K        // leaf: entry keys; inner: least key of each child
	vals  valueArray // leaf only
	kids  []*node[K] // inner only
	size  int        // entries in the subtree
}

// owner identifies a Builder. It is not empty, so that two owners never
// share an address.
type owner struct{ _ byte }

func (n *node[K]) leaf() bool { return n.kids == nil }

func (n *node[K]) slot(i int) slot { return slot{n.vals, i} }

// copyFrom copies src's suffix into fresh parallel arrays. The keys
// determine both the length and the capacity of the leaf values.
// src may be n itself when a builder grows or trims its own node.
func (n *node[K]) copyFrom(src *node[K], start, capacity int, v valueOps) {
	width := len(src.keys) - start
	keys := make([]K, width, capacity)
	copy(keys, src.keys[start:])
	n.keys = keys
	if src.leaf() {
		n.vals = v.clone(src.vals, start, width, capacity)
	} else {
		kids := make([]*node[K], width, capacity)
		copy(kids, src.kids[start:])
		n.kids = kids
	}
}

// editable returns a node owned by o with room for extra new entries.
func (n *node[K]) editable(o *owner, v valueOps, extra int) *node[K] {
	width := len(n.keys) + extra
	if o != nil && n.owner == o {
		if width > cap(n.keys) {
			// A merge may need more than a normal split before redistribution.
			capacity := min(2*width, maxOf(n)+1)
			n.copyFrom(n, 0, max(width, capacity), v)
		}
		return n
	}
	c := &node[K]{owner: o, size: n.size}
	c.copyFrom(n, 0, width, v)
	return c
}

// child finds the last separator at or below k, falling back to
// slot zero for a new minimum.
func (n *node[K]) child(k K) int {
	i := 0
	for width := len(n.keys); width > 1; {
		half := width / 2
		mid := i + half
		if cmp.Less(k, n.keys[mid]) {
			mid = i
		}
		i = mid
		width -= half
	}
	return i
}

func get[K cmp.Ordered, V any](n *node[K], k K) (V, bool) {
	for n != nil {
		if n.leaf() {
			if i, ok := slices.BinarySearch(n.keys, k); ok {
				return view[V](n.vals, len(n.keys))[i], true
			}
			break
		}
		n = n.kids[n.child(k)]
	}
	var zero V
	return zero, false
}

// insert opens a slot in a slice with spare capacity.
func insert[T any](s []T, i int, entry T) []T {
	s = s[:len(s)+1]
	copy(s[i+1:], s[i:])
	s[i] = entry
	return s
}

func (n *node[K]) setLeaf(o *owner, k K, v valueOps, dst *slot) (*node[K], *node[K], bool) {
	i, found := slices.BinarySearch(n.keys, k)
	if found {
		c := n.editable(o, v, 0)
		*dst = c.slot(i)
		return c, nil, false
	}
	c := n.editable(o, v, 1)
	if i < c.size {
		v.move(c.vals, i+1, c.vals, i, c.size-i)
	}
	c.keys = insert(c.keys, i, k)
	c.size++
	if len(c.keys) <= maxLeaf {
		*dst = c.slot(i)
		return c, nil, true
	}
	right := c.split(o, v, i)
	if i < c.size {
		*dst = c.slot(i)
	} else {
		*dst = right.slot(i - c.size)
	}
	return c, right, true
}

// set returns the updated node and any new right sibling. The caller
// writes the value directly into the final slot, even after a split.
func set[K cmp.Ordered](o *owner, n *node[K], k K, v valueOps, dst *slot) (*node[K], *node[K], bool) {
	if n.leaf() {
		return n.setLeaf(o, k, v, dst)
	}
	i := n.child(k)
	kid, sib, added := set(o, n.kids[i], k, v, dst)
	extra := 0
	if sib != nil {
		extra++
	}
	c := n.editable(o, v, extra)
	c.kids[i], c.keys[i] = kid, kid.keys[0]
	if added {
		c.size++
	}
	if sib == nil {
		return c, nil, added
	}
	c.keys = insert(c.keys, i+1, sib.keys[0])
	c.kids = insert(c.kids, i+1, sib)
	if len(c.kids) <= maxInner {
		return c, nil, added
	}
	return c, c.split(o, v, i+1), added
}

// split moves the upper part of the overfull node n into a new right
// sibling. Ascending loads leave full nodes.
func (n *node[K]) split(o *owner, v valueOps, i int) *node[K] {
	w := len(n.keys)
	at := w / 2
	if i == w-1 {
		at = w - 1
	}
	r := &node[K]{owner: o}
	r.copyFrom(n, at, w-at+1, v)
	clear(n.keys[at:])
	n.keys = n.keys[:at]
	if n.leaf() {
		v.move(n.vals, at, valueArray{}, 0, w-at)
		r.size = w - at
	} else {
		clear(n.kids[at:])
		n.kids = n.kids[:at]
		for _, kid := range r.kids {
			r.size += kid.size
		}
	}
	n.size -= r.size
	return r
}

// remove drops a child or entry from an editable node.
func (n *node[K]) remove(v valueOps, i int) {
	n.keys = slices.Delete(n.keys, i, i+1)
	if n.leaf() {
		v.move(n.vals, i, n.vals, i+1, len(n.keys)-i)
		v.move(n.vals, len(n.keys), valueArray{}, 0, 1)
	} else {
		n.kids = slices.Delete(n.kids, i, i+1)
	}
}

// del removes k below n. It returns the new node, nil when it is empty, and
// whether k was there; n itself when it was not.
func del[K cmp.Ordered](o *owner, n *node[K], k K, v valueOps) (*node[K], bool) {
	if n.leaf() {
		i, found := slices.BinarySearch(n.keys, k)
		if !found {
			return n, false
		}
		if len(n.keys) == 1 {
			return nil, true
		}
		c := n.editable(o, v, 0)
		c.remove(v, i)
		c.size--
		return c, true
	}
	i := n.child(k)
	kid, removed := del(o, n.kids[i], k, v)
	if !removed {
		return n, false
	}
	if kid == nil && len(n.kids) == 1 {
		return nil, true
	}
	c := n.editable(o, v, 0)
	c.size--
	if kid == nil {
		c.remove(v, i)
		return c, true
	}
	c.kids[i], c.keys[i] = kid, kid.keys[0]
	if len(c.kids) > 1 && len(kid.keys) < maxOf(kid)/minDiv {
		c.rebalance(o, v, i)
	}
	return c, true
}

func maxOf[K cmp.Ordered](n *node[K]) int {
	if n.leaf() {
		return maxLeaf
	}
	return maxInner
}

// rebalance joins an underfull child with a neighbour. If the result
// is too wide, split it evenly just as for insertion.
func (n *node[K]) rebalance(o *owner, v valueOps, i int) {
	if i+1 == len(n.kids) {
		i--
	}
	left, right := n.kids[i], n.kids[i+1]
	joined := left.editable(o, v, len(right.keys))
	joined.keys = append(joined.keys, right.keys...)
	if joined.leaf() {
		v.move(joined.vals, joined.size, right.vals, 0, right.size)
	} else {
		joined.kids = append(joined.kids, right.kids...)
	}
	joined.size += right.size
	n.kids[i], n.keys[i] = joined, joined.keys[0]
	if len(joined.keys) <= maxOf(joined) {
		n.remove(v, i+1)
		return
	}
	sib := joined.split(o, v, 0)
	n.kids[i+1], n.keys[i+1] = sib, sib.keys[0]
}

func treeSet[K cmp.Ordered, V any](o *owner, root *node[K], k K, val V) *node[K] {
	if root == nil {
		vals := arrayOf([]V{val})
		return &node[K]{owner: o, keys: []K{k}, vals: vals, size: 1}
	}
	var dst slot
	root, sib, _ := set(o, root, k, operations[V](), &dst)
	view[V](dst.array, dst.index+1)[dst.index] = val
	if sib != nil {
		root = &node[K]{
			owner: o,
			keys:  []K{root.keys[0], sib.keys[0]},
			kids:  []*node[K]{root, sib},
			size:  root.size + sib.size,
		}
	}
	return root
}

func treeDel[K cmp.Ordered](o *owner, root *node[K], k K, v valueOps) (*node[K], bool) {
	if root == nil {
		return nil, false
	}
	root, removed := del(o, root, k, v)
	for root != nil && !root.leaf() && len(root.kids) == 1 {
		root = root.kids[0]
	}
	return root, removed
}

type seekMode uint8

const (
	seekAll seekMode = iota
	seekAtOrAfter
	seekAfter
)

// ascend yields entries in ascending key order from the lower bound set by
// mode. It reports false when yield stopped.
func ascend[K cmp.Ordered, V any](n *node[K], bound K, mode seekMode, yield func(K, V) bool) bool {
	if n.leaf() {
		i := 0
		if mode != seekAll {
			var found bool
			i, found = slices.BinarySearch(n.keys, bound)
			if found && mode == seekAfter {
				i++
			}
		}
		keys, vals := n.keys, view[V](n.vals, len(n.keys))
		for ; i < len(keys); i++ {
			if !yield(keys[i], vals[i]) {
				return false
			}
		}
		return true
	}
	i := 0
	if mode != seekAll {
		i = n.child(bound)
	}
	for ; i < len(n.kids); i++ {
		if !ascend(n.kids[i], bound, mode, yield) {
			return false
		}
		mode = seekAll
	}
	return true
}

// descend yields the entries of n with keys below before (all when !from),
// in descending order.
func descend[K cmp.Ordered, V any](n *node[K], before K, from bool, yield func(K, V) bool) bool {
	if n.leaf() {
		i := len(n.keys) - 1
		if from {
			j, _ := slices.BinarySearch(n.keys, before)
			i = j - 1
		}
		keys, vals := n.keys, view[V](n.vals, len(n.keys))
		for ; i >= 0; i-- {
			if !yield(keys[i], vals[i]) {
				return false
			}
		}
		return true
	}
	i := len(n.kids) - 1
	if from {
		i = n.child(before)
	}
	for ; i >= 0; i-- {
		if !descend(n.kids[i], before, from, yield) {
			return false
		}
		from = false
	}
	return true
}

// rank returns the number of keys below k in n.
func rank[K cmp.Ordered](n *node[K], k K) int {
	r := 0
	for n != nil {
		if n.leaf() {
			i, _ := slices.BinarySearch(n.keys, k)
			return r + i
		}
		i := n.child(k)
		for _, kid := range n.kids[:i] {
			r += kid.size
		}
		n = n.kids[i]
	}
	return r
}

// at returns the entry of index i (0 ≤ i < n.size) in key order.
func at[K cmp.Ordered, V any](n *node[K], i int) (K, V) {
	for !n.leaf() {
		for _, kid := range n.kids {
			if i < kid.size {
				n = kid
				break
			}
			i -= kid.size
		}
	}
	return n.keys[i], view[V](n.vals, len(n.keys))[i]
}

// trim gives the nodes that o owns, which inserts may have left with spare
// room, their exact size. Nodes that o owns are only below others it owns,
// so trim costs what the Builder touched.
func (n *node[K]) trim(o *owner, v valueOps) {
	if n.owner != o {
		return
	}
	if cap(n.keys)-len(n.keys) > 1 {
		n.copyFrom(n, 0, len(n.keys), v)
	}
	for _, kid := range n.kids {
		kid.trim(o, v)
	}
}
