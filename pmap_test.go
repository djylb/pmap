package pmap

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
)

// check verifies the tree invariants below root: keys ascend, inner keys are
// the least key of each child, sizes add up, widths are bounded, no node is
// empty, and all leaves lie at one depth.
func check[K cmp.Ordered, V any](t testing.TB, root *node[K, V]) {
	t.Helper()
	if root == nil {
		return
	}
	leafDepth := -1
	var walk func(n *node[K, V], depth int) int
	walk = func(n *node[K, V], depth int) int {
		if len(n.keys) == 0 {
			t.Fatalf("empty node at depth %d", depth)
		}
		for i := 1; i < len(n.keys); i++ {
			if cmp.Compare(n.keys[i-1], n.keys[i]) >= 0 {
				t.Fatalf("keys not strictly ascending: %v", n.keys)
			}
		}
		if n.leaf() {
			if len(n.keys) > maxLeaf || len(n.vals) != len(n.keys) {
				t.Fatalf("leaf width %d/%d", len(n.keys), len(n.vals))
			}
			if leafDepth < 0 {
				leafDepth = depth
			} else if leafDepth != depth {
				t.Fatalf("leaves at depths %d and %d", leafDepth, depth)
			}
			if n.size != len(n.keys) {
				t.Fatalf("leaf size %d of %d", n.size, len(n.keys))
			}
			return n.size
		}
		if len(n.kids) > maxInner || len(n.kids) != len(n.keys) || n.vals != nil {
			t.Fatalf("inner width %d/%d", len(n.keys), len(n.kids))
		}
		sum := 0
		for i, kid := range n.kids {
			if cmp.Compare(kid.keys[0], n.keys[i]) != 0 {
				t.Fatalf("separator %v of child led by %v", n.keys[i], kid.keys[0])
			}
			if i > 0 && cmp.Compare(kid.keys[0], lastKey(n.kids[i-1])) <= 0 {
				t.Fatal("children overlap")
			}
			sum += walk(kid, depth+1)
		}
		if n.size != sum {
			t.Fatalf("inner size %d of %d", n.size, sum)
		}
		return sum
	}
	walk(root, 0)
}

func lastKey[K cmp.Ordered, V any](n *node[K, V]) K {
	for !n.leaf() {
		n = n.kids[len(n.kids)-1]
	}
	return n.keys[len(n.keys)-1]
}

// model is the reference: a Go map plus its sorted keys.
type model map[int64]int

func (m model) sorted() []int64 { return slices.Sorted(maps.Keys(m)) }

// same compares every read of p against the model.
func same(t *testing.T, r *rand.Rand, p Map[int64, int], m model) {
	t.Helper()
	check(t, p.root)
	if p.Len() != len(m) {
		t.Fatalf("Len %d, model %d", p.Len(), len(m))
	}
	ks := m.sorted()
	var got []int64
	for k, v := range p.All() {
		if m[k] != v {
			t.Fatalf("All %d=%d, model %d", k, v, m[k])
		}
		got = append(got, k)
	}
	if !slices.Equal(got, ks) {
		t.Fatalf("All keys %v, model %v", got, ks)
	}
	got = got[:0]
	for k := range p.Backward() {
		got = append(got, k)
	}
	slices.Reverse(got)
	if !slices.Equal(got, ks) {
		t.Fatal("Backward differs")
	}
	for range 8 {
		k := pickKey(r, ks)
		v, ok := p.Get(k)
		mv, mok := m[k]
		if ok != mok || v != mv || p.Has(k) != mok {
			t.Fatalf("Get(%d) = %d,%v, model %d,%v", k, v, ok, mv, mok)
		}
		i, _ := slices.BinarySearch(ks, k)
		if p.Rank(k) != i {
			t.Fatalf("Rank(%d) = %d, model %d", k, p.Rank(k), i)
		}
		if i < len(ks) {
			if ak, av := p.At(i); ak != ks[i] || av != m[ks[i]] {
				t.Fatalf("At(%d) = %d", i, ak)
			}
		}
		// A page after and before cursor k.
		lim := r.IntN(40)
		want := ks[i:]
		if len(want) > 0 && want[0] == k {
			want = want[1:]
		}
		want = want[:min(lim, len(want))]
		got = got[:0]
		for gk := range p.After(k) {
			if len(got) == lim {
				break
			}
			got = append(got, gk)
		}
		if !slices.Equal(got, want) && (len(got) > 0 || len(want) > 0) {
			t.Fatalf("After(%d) %v, model %v", k, got, want)
		}
		want = slices.Clone(ks[:i])
		slices.Reverse(want)
		want = want[:min(lim, len(want))]
		got = got[:0]
		for gk := range p.Before(k) {
			if len(got) == lim {
				break
			}
			got = append(got, gk)
		}
		if !slices.Equal(got, want) && (len(got) > 0 || len(want) > 0) {
			t.Fatalf("Before(%d) %v, model %v", k, got, want)
		}
	}
}

// pickKey returns a key of ks, a neighbour of one, or an extreme.
func pickKey(r *rand.Rand, ks []int64) int64 {
	switch x := r.IntN(10); {
	case len(ks) > 0 && x < 6:
		return ks[r.IntN(len(ks))]
	case len(ks) > 0 && x < 8:
		return ks[r.IntN(len(ks))] + int64(r.IntN(3)) - 1
	case x == 8:
		return []int64{math.MinInt64, math.MaxInt64, 0, -1}[r.IntN(4)]
	default:
		return r.Int64N(1<<20) - 1<<19
	}
}

// keySpace draws new keys: a dense range, so that leaves fill and empty and
// nodes merge and split, a sparse one, ascending runs, and extremes.
type keySpace struct {
	r    *rand.Rand
	next int64
}

func (s *keySpace) key() int64 {
	switch x := s.r.IntN(10); {
	case x < 5:
		return s.r.Int64N(3000)
	case x < 7:
		s.next++
		return 10000 + s.next
	case x < 9:
		return s.r.Int64() - math.MaxInt64/2
	default:
		return []int64{math.MinInt64, math.MaxInt64, math.MinInt64 + 1, math.MaxInt64 - 1}[s.r.IntN(4)]
	}
}

type version struct {
	p Map[int64, int]
	m model
}

// TestDifferential runs random changes against the model, through With,
// Without and Builder, keeps every tenth version, and checks that old
// versions stay as they were and that Diff between any two matches the
// model.
func TestDifferential(t *testing.T) {
	steps := 20000
	if testing.Short() {
		steps = 10000
	}
	r := rand.New(rand.NewPCG(1, 2))
	ks := &keySpace{r: r}
	cur := version{m: model{}}
	var old []version
	for step := range steps {
		next := version{p: cur.p, m: maps.Clone(cur.m)}
		switch x := r.IntN(20); {
		case x < 9:
			k, v := ks.key(), r.Int()
			next.p, next.m[k] = next.p.With(k, v), v
		case x < 16:
			k := pickKey(r, cur.m.sorted())
			next.p = next.p.Without(k)
			delete(next.m, k)
			if _, ok := cur.m[k]; !ok && next.p.root != cur.p.root {
				t.Fatal("Without of an absent key copied")
			}
		case x < 19:
			// A batch through a Builder.
			b := NewBuilder(next.p)
			for range r.IntN(200) {
				if r.IntN(3) == 0 {
					k := pickKey(r, next.m.sorted())
					_, had := next.m[k]
					if b.Delete(k) != had {
						t.Fatal("Builder.Delete result")
					}
					delete(next.m, k)
				} else {
					k, v := ks.key(), r.Int()
					b.Set(k, v)
					next.m[k] = v
				}
				if b.Len() != len(next.m) {
					t.Fatal("Builder.Len")
				}
			}
			next.p = b.Map()
			// Later changes to the builder leave the result alone.
			b.Set(ks.key(), -1)
			b.Delete(pickKey(r, next.m.sorted()))
		default:
			// Delete a run, to empty leaves and merge nodes.
			sk := cur.m.sorted()
			if len(sk) > 0 {
				i := r.IntN(len(sk))
				for _, k := range sk[i:min(i+r.IntN(300), len(sk))] {
					next.p = next.p.Without(k)
					delete(next.m, k)
				}
			}
		}
		if next.p.Len() != len(next.m) {
			t.Fatalf("step %d: Len = %d, want %d", step, next.p.Len(), len(next.m))
		}
		if step%10 == 0 {
			same(t, r, cur.p, cur.m)
			old = append(old, cur)
		}
		if len(old) > 0 && step%7 == 0 {
			o := old[r.IntN(len(old))]
			diffSame(t, o, next)
			diffSame(t, next, o)
		}
		cur = next
	}
	same(t, r, cur.p, cur.m)
	for _, o := range old {
		same(t, r, o.p, o.m)
	}
}

func diffSame(t *testing.T, a, b version) {
	t.Helper()
	var want []int64
	for k, v := range a.m {
		if bv, ok := b.m[k]; !ok || bv != v {
			want = append(want, k)
		}
	}
	for k := range b.m {
		if _, ok := a.m[k]; !ok {
			want = append(want, k)
		}
	}
	slices.Sort(want)
	got := slices.Collect(Diff(a.p, b.p, func(x, y int) bool { return x == y }))
	if !slices.Equal(got, want) && (len(got) > 0 || len(want) > 0) {
		t.Fatalf("Diff %v, model %v", got, want)
	}
}

// TestDiffCost checks that Diff of a derived version opens only the changed
// paths.
func TestDiffCost(t *testing.T) {
	b := NewBuilder(Map[int64, int]{})
	for i := range int64(100000) {
		b.Set(i*3, int(i))
	}
	a := b.Map()
	c := a.With(150001, 1).Without(3000).With(299997, 7)
	calls := 0
	diff(a.root, c.root, func(int64, int, bool, int, bool) bool { calls++; return true })
	if calls > 4*maxLeaf {
		t.Fatalf("diff visited %d entries for 3 changes", calls)
	}
	got := slices.Collect(Diff(a, c, func(x, y int) bool { return x == y }))
	if !slices.Equal(got, []int64{3000, 150001, 299997}) {
		t.Fatalf("Diff = %v", got)
	}
	// Stopping early.
	for range Diff(a, c, func(x, y int) bool { return x == y }) {
		break
	}
}

func TestEmptyAndSmall(t *testing.T) {
	var m Map[string, int]
	if m.Len() != 0 || m.Has("a") || m.Without("a").root != nil {
		t.Fatal("zero Map not empty")
	}
	for range m.All() {
		t.Fatal("zero Map yields")
	}
	for range m.After("") {
		t.Fatal("zero Map yields")
	}
	if m.Rank("x") != 0 {
		t.Fatal("Rank of empty")
	}
	m1 := m.With("b", 2).With("a", 1).With("c", 3)
	if m1.root.kids != nil || m1.Len() != 3 {
		t.Fatal("a small map is not one leaf")
	}
	if got := slices.Collect(maps.Keys(maps.Collect(m1.All()))); len(got) != 3 {
		t.Fatal("All")
	}
	if m.Len() != 0 {
		t.Fatal("zero Map changed")
	}
	if m1.Without("a").Without("b").Without("c").root != nil {
		t.Fatal("emptied map keeps a node")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("At out of range did not panic")
		}
	}()
	m1.At(3)
}

func TestSet(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	var s Set[int64]
	ref := map[int64]bool{}
	var olds []Set[int64]
	var oldRefs [][]int64
	for step := range 10000 {
		id := r.Int64N(4000)
		if r.IntN(3) == 0 {
			s = s.Without(id)
			delete(ref, id)
		} else {
			s = s.With(id)
			ref[id] = true
		}
		ids := slices.Sorted(maps.Keys(ref))
		if s.Len() != len(ids) || s.Has(id) != ref[id] {
			t.Fatal("Len/Has")
		}
		lo, hi := r.Int64N(4200)-100, r.Int64N(4200)-100
		i, _ := slices.BinarySearch(ids, lo)
		j, _ := slices.BinarySearch(ids, hi)
		if s.Rank(lo) != i || s.Count(lo, hi) != max(j-i, 0) {
			t.Fatalf("Rank/Count(%d,%d) = %d,%d, model %d,%d", lo, hi, s.Rank(lo), s.Count(lo, hi), i, max(j-i, 0))
		}
		if i < len(ids) && s.At(i) != ids[i] {
			t.Fatal("At")
		}
		if step%100 == 0 {
			if !slices.Equal(slices.Collect(s.All()), ids) {
				t.Fatal("All")
			}
			back := slices.Collect(s.Backward())
			slices.Reverse(back)
			if !slices.Equal(back, ids) {
				t.Fatal("Backward")
			}
			var page []int64
			for x := range s.After(lo) {
				if len(page) == 10 {
					break
				}
				page = append(page, x)
			}
			want := ids[i:]
			if len(want) > 0 && want[0] == lo {
				want = want[1:]
			}
			if !slices.Equal(page, want[:min(10, len(want))]) && len(page)+len(want) > 0 {
				t.Fatal("After")
			}
			page = page[:0]
			for x := range s.Before(lo) {
				if len(page) == 10 {
					break
				}
				page = append(page, x)
			}
			want = slices.Clone(ids[:i])
			slices.Reverse(want)
			if !slices.Equal(page, want[:min(10, len(want))]) && len(page)+len(want) > 0 {
				t.Fatal("Before")
			}
			olds, oldRefs = append(olds, s), append(oldRefs, ids)
		}
	}
	for i, o := range olds {
		if !slices.Equal(slices.Collect(o.All()), oldRefs[i]) {
			t.Fatal("old Set changed")
		}
	}
	// Builder and DiffSets.
	b := NewSetBuilder(s)
	b.Add(-5)
	b.Delete(olds[0].At(0))
	if b.Len() != s.Len()+1-boolInt(s.Has(olds[0].At(0))) {
		t.Fatal("SetBuilder.Len")
	}
	s2 := b.Set()
	d := slices.Collect(DiffSets(s, s2))
	want := []int64{-5}
	if s.Has(olds[0].At(0)) {
		want = append(want, olds[0].At(0))
	}
	slices.Sort(want)
	if !slices.Equal(d, want) {
		t.Fatalf("DiffSets %v, want %v", d, want)
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// TestConcurrentReaders reads snapshots from many goroutines while a writer
// derives new versions from them; run with -race.
func TestConcurrentReaders(t *testing.T) {
	b := NewBuilder(Map[int64, int]{})
	for i := range int64(5000) {
		b.Set(i, int(i))
	}
	base := b.Map()
	var wg, started sync.WaitGroup
	started.Add(4)
	stop := make(chan struct{})
	errs := make(chan string, 8)
	for g := range 4 {
		wg.Go(func() {
			started.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				n := 0
				for k, v := range base.All() {
					if int(k) != v {
						errs <- fmt.Sprintf("reader %d: %d=%d", g, k, v)
						return
					}
					n++
				}
				if n != 5000 || base.Len() != 5000 {
					errs <- "reader saw a changed snapshot"
					return
				}
				if v, _ := base.Get(int64(g * 7)); v != g*7 {
					errs <- "Get changed"
					return
				}
			}
		})
	}
	started.Wait()
	m := base
	r := rand.New(rand.NewPCG(5, 6))
	for i := range 20000 {
		k := r.Int64N(6000)
		if i%3 == 0 {
			m = m.Without(k)
		} else {
			m = m.With(k, -1)
		}
		if i%1000 == 0 {
			b.Set(k, -2)
			b.Delete(k + 1)
			_ = b.Map()
		}
	}
	close(stop)
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
}

// TestDenseAfterDeletes checks that deletes merge sparse nodes.
func TestDenseAfterDeletes(t *testing.T) {
	b := NewBuilder(Map[int64, int]{})
	for i := range int64(100000) {
		b.Set(i, 0)
	}
	m := b.Map()
	r := rand.New(rand.NewPCG(7, 8))
	for i := range int64(100000) {
		if r.IntN(100) < 97 {
			m = m.Without(i)
		}
	}
	check(t, m.root)
	leaves := 0
	var walk func(n *node[int64, int])
	walk = func(n *node[int64, int]) {
		if n.leaf() {
			leaves++
			return
		}
		for _, k := range n.kids {
			walk(k)
		}
	}
	walk(m.root)
	if bound := 2*m.Len()/(maxLeaf/minDiv) + 2; leaves > bound {
		t.Fatalf("%d leaves for %d entries, bound %d", leaves, m.Len(), bound)
	}
}
