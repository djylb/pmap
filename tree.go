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

type node[K cmp.Ordered, V any] struct {
	owner *owner        // the Builder that may change it in place, or nil
	keys  []K           // leaf: entry keys; inner: least key of each child
	vals  []V           // leaf only
	kids  []*node[K, V] // inner only
	size  int           // entries in the subtree
}

// owner identifies a Builder. It is not empty, so that two owners never
// share an address.
type owner struct{ _ byte }

func (n *node[K, V]) leaf() bool { return n.kids == nil }

func (n *node[K, V]) width() int { return len(n.keys) }

// editable returns n itself when o owns it, else a copy that o owns, with
// room for one more entry.
func (n *node[K, V]) editable(o *owner) *node[K, V] {
	if o != nil && n.owner == o {
		return n
	}
	c := &node[K, V]{owner: o, size: n.size}
	c.keys = append(make([]K, 0, len(n.keys)+1), n.keys...)
	if n.leaf() {
		c.vals = append(make([]V, 0, len(n.vals)+1), n.vals...)
	} else {
		c.kids = append(make([]*node[K, V], 0, len(n.kids)+1), n.kids...)
	}
	return c
}

// child returns the index of the child of inner node n whose range holds k.
func (n *node[K, V]) child(k K) int {
	i, found := slices.BinarySearch(n.keys, k)
	if found {
		return i
	}
	if i > 0 {
		i--
	}
	return i
}

func get[K cmp.Ordered, V any](n *node[K, V], k K) (V, bool) {
	for n != nil {
		if n.leaf() {
			if i, ok := slices.BinarySearch(n.keys, k); ok {
				return n.vals[i], true
			}
			break
		}
		n = n.kids[n.child(k)]
	}
	var zero V
	return zero, false
}

// set maps k to v below n. It returns the new node, a new right sibling when
// n split, and whether k was added.
func set[K cmp.Ordered, V any](o *owner, n *node[K, V], k K, v V) (*node[K, V], *node[K, V], bool) {
	if n.leaf() {
		i, found := slices.BinarySearch(n.keys, k)
		c := n.editable(o)
		if found {
			c.vals[i] = v
			return c, nil, false
		}
		c.keys = slices.Insert(c.keys, i, k)
		c.vals = slices.Insert(c.vals, i, v)
		c.size++
		if len(c.keys) <= maxLeaf {
			return c, nil, true
		}
		return c, c.split(o, i), true
	}
	i := n.child(k)
	kid, sib, added := set(o, n.kids[i], k, v)
	c := n.editable(o)
	c.kids[i], c.keys[i] = kid, kid.keys[0]
	if added {
		c.size++
	}
	if sib == nil {
		return c, nil, added
	}
	c.keys = slices.Insert(c.keys, i+1, sib.keys[0])
	c.kids = slices.Insert(c.kids, i+1, sib)
	if len(c.kids) <= maxInner {
		return c, nil, added
	}
	return c, c.split(o, i+1), added
}

// split moves the upper part of the overfull node n, which o owns, into a
// new right sibling. When the entry at i was appended at the end, n keeps
// all but it, so that ascending loads leave full nodes.
func (n *node[K, V]) split(o *owner, i int) *node[K, V] {
	w := len(n.keys)
	at := w / 2
	if i == w-1 {
		at = w - 1
	}
	r := &node[K, V]{owner: o}
	r.keys = append(make([]K, 0, w-at+1), n.keys[at:]...)
	clear(n.keys[at:])
	n.keys = n.keys[:at:at]
	if n.leaf() {
		r.vals = append(make([]V, 0, w-at+1), n.vals[at:]...)
		clear(n.vals[at:])
		n.vals = n.vals[:at:at]
		r.size = len(r.keys)
	} else {
		r.kids = append(make([]*node[K, V], 0, w-at+1), n.kids[at:]...)
		clear(n.kids[at:])
		n.kids = n.kids[:at:at]
		for _, kid := range r.kids {
			r.size += kid.size
		}
	}
	n.size -= r.size
	return r
}

// del removes k below n. It returns the new node, nil when it is empty, and
// whether k was there; n itself when it was not.
func del[K cmp.Ordered, V any](o *owner, n *node[K, V], k K) (*node[K, V], bool) {
	if n.leaf() {
		i, found := slices.BinarySearch(n.keys, k)
		if !found {
			return n, false
		}
		if len(n.keys) == 1 {
			return nil, true
		}
		c := n.editable(o)
		c.keys = slices.Delete(c.keys, i, i+1)
		c.vals = slices.Delete(c.vals, i, i+1)
		c.size--
		return c, true
	}
	i := n.child(k)
	kid, removed := del(o, n.kids[i], k)
	if !removed {
		return n, false
	}
	c := n.editable(o)
	c.size--
	if kid == nil {
		if len(c.kids) == 1 {
			return nil, true
		}
		c.keys = slices.Delete(c.keys, i, i+1)
		c.kids = slices.Delete(c.kids, i, i+1)
		return c, true
	}
	c.kids[i], c.keys[i] = kid, kid.keys[0]
	if len(c.kids) > 1 && kid.width() < maxOf(kid)/minDiv {
		c.rebalance(o, i)
	}
	return c, true
}

func maxOf[K cmp.Ordered, V any](n *node[K, V]) int {
	if n.leaf() {
		return maxLeaf
	}
	return maxInner
}

// rebalance merges the underfull child i of n, which o owns, with a
// neighbour, or spreads their entries evenly when they do not fit in one.
func (n *node[K, V]) rebalance(o *owner, i int) {
	j := i + 1
	if j == len(n.kids) {
		i, j = i-1, i
	}
	l, r := n.kids[i], n.kids[j]
	w := l.width() + r.width()
	if w <= maxOf(l) {
		m := l.editable(o)
		m.keys = append(m.keys, r.keys...)
		m.vals = append(m.vals, r.vals...)
		m.kids = append(m.kids, r.kids...)
		m.size += r.size
		n.kids[i], n.keys[i] = m, m.keys[0]
		n.keys = slices.Delete(n.keys, j, j+1)
		n.kids = slices.Delete(n.kids, j, j+1)
		return
	}
	// Spread: rebuild both from the joined entries.
	keys := append(append(make([]K, 0, w), l.keys...), r.keys...)
	at := w / 2
	nl := &node[K, V]{owner: o, keys: append(make([]K, 0, at+1), keys[:at]...)}
	nr := &node[K, V]{owner: o, keys: append(make([]K, 0, w-at+1), keys[at:]...)}
	if l.leaf() {
		vals := append(append(make([]V, 0, w), l.vals...), r.vals...)
		nl.vals = append(make([]V, 0, at+1), vals[:at]...)
		nr.vals = append(make([]V, 0, w-at+1), vals[at:]...)
		nl.size, nr.size = at, w-at
	} else {
		kids := append(append(make([]*node[K, V], 0, w), l.kids...), r.kids...)
		nl.kids = append(make([]*node[K, V], 0, at+1), kids[:at]...)
		nr.kids = append(make([]*node[K, V], 0, w-at+1), kids[at:]...)
		for _, kid := range nl.kids {
			nl.size += kid.size
		}
		nr.size = l.size + r.size - nl.size
	}
	n.kids[i], n.keys[i] = nl, nl.keys[0]
	n.kids[j], n.keys[j] = nr, nr.keys[0]
}

// treeSet maps k to v in the tree at root.
func treeSet[K cmp.Ordered, V any](o *owner, root *node[K, V], k K, v V) (*node[K, V], bool) {
	if root == nil {
		return &node[K, V]{owner: o, keys: []K{k}, vals: []V{v}, size: 1}, true
	}
	root, sib, added := set(o, root, k, v)
	if sib != nil {
		root = &node[K, V]{
			owner: o,
			keys:  []K{root.keys[0], sib.keys[0]},
			kids:  []*node[K, V]{root, sib},
			size:  root.size + sib.size,
		}
	}
	return root, added
}

// treeDel removes k from the tree at root.
func treeDel[K cmp.Ordered, V any](o *owner, root *node[K, V], k K) (*node[K, V], bool) {
	if root == nil {
		return nil, false
	}
	root, removed := del(o, root, k)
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
func ascend[K cmp.Ordered, V any](n *node[K, V], bound K, mode seekMode, yield func(K, V) bool) bool {
	if n.leaf() {
		i := 0
		if mode != seekAll {
			var found bool
			i, found = slices.BinarySearch(n.keys, bound)
			if found && mode == seekAfter {
				i++
			}
		}
		for ; i < len(n.keys); i++ {
			if !yield(n.keys[i], n.vals[i]) {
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
func descend[K cmp.Ordered, V any](n *node[K, V], before K, from bool, yield func(K, V) bool) bool {
	if n.leaf() {
		i := len(n.keys) - 1
		if from {
			j, _ := slices.BinarySearch(n.keys, before)
			i = j - 1
		}
		for ; i >= 0; i-- {
			if !yield(n.keys[i], n.vals[i]) {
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
func rank[K cmp.Ordered, V any](n *node[K, V], k K) int {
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
func at[K cmp.Ordered, V any](n *node[K, V], i int) (K, V) {
	for !n.leaf() {
		for _, kid := range n.kids {
			if i < kid.size {
				n = kid
				break
			}
			i -= kid.size
		}
	}
	return n.keys[i], n.vals[i]
}

// trim gives the nodes that o owns, which inserts may have left with spare
// room, their exact size. Nodes that o owns are only below others it owns,
// so trim costs what the Builder touched.
func (n *node[K, V]) trim(o *owner) {
	if n.owner != o {
		return
	}
	if cap(n.keys)-len(n.keys) > 1 {
		n.keys = slices.Clone(n.keys)
		n.vals = slices.Clone(n.vals)
		n.kids = slices.Clone(n.kids)
	}
	for _, kid := range n.kids {
		kid.trim(o)
	}
}
