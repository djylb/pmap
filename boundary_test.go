package pmap

import (
	"cmp"
	"errors"
	"iter"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestFloatKeyOrder(t *testing.T) {
	type key float64
	firstNaN := key(math.NaN())
	secondNaN := key(math.Float64frombits(0x7ff8000000001234))
	negZero := key(math.Copysign(0, -1))
	var b Builder[key, string]
	b.Set(firstNaN, "first")
	b.Set(negZero, "negative zero")
	b.Set(key(math.Inf(-1)), "minus infinity")
	for i := range 2 * maxLeaf {
		b.Set(key(i+1), "finite")
	}
	b.Set(key(math.Inf(1)), "plus infinity")
	base := b.Map()
	// A second NaN must find and replace the first across an inner node.
	b.Set(secondNaN, "second")
	b.Set(0, "zero")
	current := b.Map()
	check(t, current.root)
	if base.Len() != current.Len() || current.Rank(secondNaN) != 0 || current.Rank(0) != 2 {
		t.Fatal("equivalent keys changed the map's order or size")
	}
	if v, ok := current.Get(secondNaN); !ok || v != "second" {
		t.Fatalf("Get(NaN) = %q, %v", v, ok)
	}
	if v, _ := base.Get(secondNaN); v != "first" {
		t.Fatalf("base Get(NaN) = %q", v)
	}
	if k, _ := current.At(0); math.Float64bits(float64(k)) != math.Float64bits(float64(firstNaN)) {
		t.Fatal("replacement changed the stored NaN")
	}
	if k, v := current.At(2); !math.Signbit(float64(k)) || v != "zero" {
		t.Fatalf("At(2) = %v, %q", k, v)
	}
	if k, _ := current.At(current.Len() - 1); !math.IsInf(float64(k), 1) {
		t.Fatalf("last key = %v", k)
	}
	seq := current.After(secondNaN)
	for k := range seq {
		if !math.IsInf(float64(k), -1) {
			t.Fatalf("first key after NaN = %v", k)
		}
		break
	}
	for range current.Before(secondNaN) {
		t.Fatal("found a key before NaN")
	}
	equalKey := func(a, b key) bool { return cmp.Compare(a, b) == 0 }
	equalValue := func(a, b string) bool { return a == b }
	if got := slices.Collect(Diff(base, current, equalValue)); !slices.EqualFunc(got, []key{firstNaN, 0}, equalKey) {
		t.Fatalf("Diff = %v", got)
	}
	removed := current.Without(secondNaN).Without(0)
	if removed.Has(firstNaN) || removed.Has(negZero) {
		t.Fatal("Without left an equivalent key")
	}
	if got := slices.Collect(Diff(removed, current, equalValue)); !slices.EqualFunc(got, []key{firstNaN, 0}, equalKey) {
		t.Fatalf("Diff with added NaN = %v", got)
	}
	if got := slices.Collect(Diff(current, removed, equalValue)); !slices.EqualFunc(got, []key{firstNaN, 0}, equalKey) {
		t.Fatalf("Diff with removed NaN = %v", got)
	}
}

func TestOfCopiesEntries(t *testing.T) {
	source := map[float64]string{math.NaN(): "first", math.NaN(): "second", 1: "one"}
	m := Of(source)
	clear(source)
	v, ok := m.Get(math.NaN())
	if m.Len() != 2 || !ok || (v != "first" && v != "second") {
		t.Fatalf("Of retained %d entries with NaN value %q (%v)", m.Len(), v, ok)
	}
	if v, ok := m.Get(1); !ok || v != "one" {
		t.Fatalf("Of was affected by an edit to the input map: Get(1) = %q, %v", v, ok)
	}
	if Of(map[string]int(nil)).Len() != 0 {
		t.Fatal("Of(nil) returned a nonempty map")
	}
}

func sequenceKeys(seq iter.Seq2[int, string]) []int { return slices.Collect(keys(seq)) }

func TestReusableIterators(t *testing.T) {
	base := Of(map[int]string{1: "one", 3: "three", 5: "five"})
	b := NewBuilder(base)
	keysAtCreation := base.Keys()
	currentKeys := b.Keys()
	forward, reverse := b.All(), b.Backward()
	after, before := b.After(2), b.Before(4)
	// Replacing the root after creating a sequence must be visible on the
	// Builder. The immutable Map's sequence still reads the original root.
	b.Set(2, "two")
	b.Delete(5)
	checkKeys := func(t *testing.T, got, want []int) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Fatalf("keys = %v, want %v", got, want)
		}
	}
	checkKeys(t, slices.Collect(keysAtCreation), []int{1, 3, 5})
	checkKeys(t, slices.Collect(currentKeys), []int{1, 2, 3})
	checkKeys(t, sequenceKeys(forward), []int{1, 2, 3})
	checkKeys(t, sequenceKeys(reverse), []int{3, 2, 1})
	checkKeys(t, sequenceKeys(after), []int{3})
	checkKeys(t, sequenceKeys(before), []int{3, 2, 1})

	for _, seq := range []iter.Seq2[int, string]{forward, reverse, after, before} {
		calls := 0
		seq(func(int, string) bool { calls++; return false })
		if calls != 1 {
			t.Fatalf("yield called %d times after early stop", calls)
		}
	}
	b.Set(4, "four")
	checkKeys(t, sequenceKeys(after), []int{3, 4})
	checkKeys(t, sequenceKeys(before), []int{3, 2, 1})
	checkKeys(t, sequenceKeys(base.After(3)), []int{5})
	checkKeys(t, sequenceKeys(base.Before(3)), []int{1})
	checkKeys(t, sequenceKeys(base.After(5)), nil)
	checkKeys(t, sequenceKeys(base.Before(1)), nil)
}

func TestDiffContracts(t *testing.T) {
	old := Of(map[int][]string{1: nil, 2: {"old"}, 3: {"same"}})
	next := Of(map[int][]string{2: {"new"}, 3: {"same"}, 4: nil})
	calls := 0
	equal := func(old, current []string) bool {
		calls++
		return slices.Equal(old, current)
	}
	changes := Diff(old, next, equal)
	for k := range changes {
		if k != 1 {
			t.Fatalf("first difference is %d", k)
		}
		break
	}
	if calls != 0 {
		t.Fatalf("equality ran %d times before visiting shared keys", calls)
	}
	for range 2 {
		calls = 0
		if got := slices.Collect(changes); !slices.Equal(got, []int{1, 2, 4}) || calls != 2 {
			t.Fatalf("Diff = %v with %d comparisons", got, calls)
		}
	}
	calls = 0
	if got := slices.Collect(Diff(old, old, equal)); len(got) != 0 || calls != 0 {
		t.Fatalf("Diff of identical root = %v with %d comparisons", got, calls)
	}
	var empty Map[int, []string]
	for _, seq := range []iter.Seq[int]{Diff(empty, old, equal), Diff(old, empty, equal)} {
		if got := slices.Collect(seq); !slices.Equal(got, []int{1, 2, 3}) {
			t.Fatalf("Diff with empty map = %v", got)
		}
	}
	if calls != 0 {
		t.Fatalf("compared values for missing entries %d times", calls)
	}
}

func TestInvalidArguments(t *testing.T) {
	var empty Map[int, int]
	m := empty.With(1, 1)
	set := (Set[int]{}).With(1)
	for name, f := range map[string]func(){
		"empty map":  func() { empty.At(0) },
		"negative":   func() { m.At(-1) },
		"past end":   func() { m.At(m.Len()) },
		"set bounds": func() { set.At(set.Len()) },
	} {
		t.Run(name, func(t *testing.T) {
			assertPanic(t, "pmap: index out of range", f)
		})
	}
	assertPanic(t, "pmap: nil equality function", func() { Diff(empty, empty, nil) })
	assertPanic(t, "pmap: nil equality function", func() { _ = DiffContent("test", empty, m, nil) })
}

func assertPanic(t *testing.T, want string, f func()) {
	t.Helper()
	defer func() {
		if got := recover(); got != want {
			t.Fatalf("panic = %v, want %q", got, want)
		}
	}()
	f()
}

func TestZeroSetBuilderSnapshots(t *testing.T) {
	var b SetBuilder[int64]
	if b.Delete(1) || b.Set().Len() != 0 {
		t.Fatal("zero SetBuilder is nonempty")
	}
	b.Add(5)
	b.Add(5)
	old := b.Set()
	b.Add(7)
	if !b.Delete(5) || b.Delete(5) {
		t.Fatal("Delete did not report membership")
	}
	newer := b.Set()
	if !slices.Equal(slices.Collect(old.All()), []int64{5}) || !slices.Equal(slices.Collect(newer.All()), []int64{7}) {
		t.Fatal("set snapshots changed")
	}
}

func TestBuilderBranches(t *testing.T) {
	base := Of(map[int]string{1: "one", 2: "two"})
	first, second := NewBuilder(base), NewBuilder(base)
	first.Set(1, "first")
	middle := first.Map()
	first.Delete(2)
	first.Set(3, "third")
	if !maps.Equal(maps.Collect(middle.All()), map[int]string{1: "first", 2: "two"}) {
		t.Fatal("a Builder edit changed a published version")
	}
	if !maps.Equal(maps.Collect(second.All()), map[int]string{1: "one", 2: "two"}) {
		t.Fatal("an edit to the first Builder changed the second")
	}
}

func TestMapEndpoints(t *testing.T) {
	var m Map[int, string]
	if k, v, ok := m.Min(); k != 0 || v != "" || ok {
		t.Fatalf("empty Min = %d, %q, %v", k, v, ok)
	}
	if k, v, ok := m.Max(); k != 0 || v != "" || ok {
		t.Fatalf("empty Max = %d, %q, %v", k, v, ok)
	}
	var b Builder[int, string]
	for i := range 2 * maxLeaf {
		b.Set(i, "value")
	}
	m = b.Map()
	if k, v, ok := m.Min(); k != 0 || v != "value" || !ok {
		t.Fatalf("Min = %d, %q, %v", k, v, ok)
	}
	if k, v, ok := m.Max(); k != 2*maxLeaf-1 || v != "value" || !ok {
		t.Fatalf("Max = %d, %q, %v", k, v, ok)
	}
}

func TestDiffEntriesAndMapEqual(t *testing.T) {
	old := Of(map[int]int{1: 0, 2: 1, 3: 2})
	current := Of(map[int]int{2: 0, 3: 2, 4: 0})
	equal := func(a, b int) bool { return a == b }
	want := map[int]EntryChange[int]{
		1: {HasOld: true},
		2: {Old: 1, HasOld: true, HasCurrent: true},
		4: {HasCurrent: true},
	}
	seq := DiffEntries(old, current, equal)
	if got := maps.Collect(seq); !maps.Equal(got, want) {
		t.Fatalf("DiffEntries = %v, want %v", got, want)
	}
	calls := 0
	seq(func(k int, _ EntryChange[int]) bool {
		calls++
		if k != 1 {
			t.Fatalf("first changed key = %d, want 1", k)
		}
		return false
	})
	if calls != 1 {
		t.Fatalf("DiffEntries yielded %d times after early stop", calls)
	}
	if MapEqual(old, current, equal) || MapEqual(old, old.Without(1), equal) ||
		!MapEqual(old, Of(map[int]int{1: 0, 2: 1, 3: 2}), equal) {
		t.Fatal("MapEqual did not compare contents")
	}
	if !MapEqual(old, old, func(int, int) bool {
		t.Fatal("MapEqual compared entries of a shared root")
		return false
	}) {
		t.Fatal("MapEqual rejected a shared root")
	}
}

func TestSetBuilderQueries(t *testing.T) {
	var b SetBuilder[string]
	b.Add("pear")
	before, after := b.Before("pear"), b.After("apple")
	b.Add("apple")
	b.Add("lime")
	for name, test := range map[string]struct {
		seq  iter.Seq[string]
		want []string
	}{
		"all":      {b.All(), []string{"apple", "lime", "pear"}},
		"keys":     {b.Keys(), []string{"apple", "lime", "pear"}},
		"after":    {after, []string{"lime", "pear"}},
		"before":   {before, []string{"lime", "apple"}},
		"backward": {b.Backward(), []string{"pear", "lime", "apple"}},
	} {
		if got := slices.Collect(test.seq); !slices.Equal(got, test.want) {
			t.Fatalf("%s = %v, want %v", name, got, test.want)
		}
	}
	s := b.Set()
	if !b.Has("pear") || b.Has("kiwi") || b.Len() != 3 || s.Rank("kiwi") != 1 || s.Count("kiwi", "pear") != 1 {
		t.Fatal("incorrect set membership, rank or count")
	}
	var independent Set[string]
	independent = independent.With("pear").With("apple").With("lime")
	if !Equal(s, independent) || Equal(s, independent.Without("lime").With("kiwi")) {
		t.Fatal("Equal did not compare set contents")
	}
}

func TestSetFloatCount(t *testing.T) {
	var s Set[float64]
	nan := math.NaN()
	s = s.With(nan).With(-1).With(1)
	if got := s.Count(nan, 1); got != 2 {
		t.Fatalf("Count(NaN, 1) = %d, want 2", got)
	}
	if got := s.Count(1, nan); got != 0 {
		t.Fatalf("Count(1, NaN) = %d, want 0", got)
	}
}

func TestDiffSkipsSharedLeafAfterInsertion(t *testing.T) {
	var b Builder[int, int]
	for i := range 2 * maxLeaf {
		b.Set(i*2, i)
	}
	old := b.Map()
	first := old.root.kids[0]
	added := first.keys[len(first.keys)-1] + 1
	current := old.With(added, -1)
	if !slices.Contains(current.root.kids, old.root.kids[1]) {
		t.Fatal("test requires a shared leaf after the insertion")
	}
	want := append(slices.Clone(first.keys), added)
	got := slices.Collect(Diff(old, current, func(int, int) bool { return false }))
	if !slices.Equal(got, want) {
		t.Fatalf("Diff = %v, want %v", got, want)
	}
}

func TestDiffContent(t *testing.T) {
	base := Of(map[int]string{2: "old", 4: "keep"})
	for _, test := range []struct {
		other Map[int, string]
		want  string
	}{
		{Of(map[int]string{2: "OLD", 4: "KEEP"}), ""},
		{base.Without(4), "pmap: map contents differ: items: 2 entries vs 1"},
		{base.With(4, "other").With(2, "new"), "pmap: map contents differ: items[2]: old vs new"},
		{base.Without(2).With(3, "new"), "pmap: map contents differ: items: 2 only in the first"},
		{base.Without(2).With(1, "new"), "pmap: map contents differ: items: 1 only in the second"},
	} {
		err := DiffContent("items", base, test.other, strings.EqualFold)
		if test.want == "" {
			if err != nil {
				t.Fatalf("DiffContent = %v, want nil", err)
			}
		} else if err == nil || !errors.Is(err, ErrContentMismatch) || err.Error() != test.want {
			t.Fatalf("DiffContent = %v, want ErrContentMismatch with message %q", err, test.want)
		}
	}
}

func TestDiffContentSkipsSharedNodes(t *testing.T) {
	var b Builder[int, int]
	for i := range 2 * maxLeaf {
		b.Set(i, i)
	}
	base := b.Map()
	next := base.With(2*maxLeaf-1, -1)
	if err := DiffContent("items", base, next, func(old, current int) bool {
		if old < maxLeaf {
			t.Fatalf("compared a value from the shared leaf: %d", old)
		}
		return old == current
	}); err == nil {
		t.Fatal("DiffContent missed the changed value")
	}
}
