package pmap

import (
	"math/rand/v2"
	"os"
	"slices"
	"testing"

	"github.com/djylb/scaletest"
)

func built(n int) (Map[int64, int], []int64) {
	r := rand.New(rand.NewPCG(10, 9))
	ks := make([]int64, n)
	b := NewBuilder(Map[int64, int]{})
	for i := range ks {
		ks[i] = r.Int64()
		b.Set(ks[i], i)
	}
	return b.Map(), ks
}

func TestSmallMapOverhead(t *testing.T) {
	var m Map[int64, int]
	if n := testing.AllocsPerRun(10, func() { _ = m.Len(); _, _ = m.Get(1); _ = m.Without(1) }); n != 0 {
		t.Fatalf("empty map ops allocate %v times", n)
	}
	m10, ks := built(10)
	if n := testing.AllocsPerRun(10, func() { _ = m10.With(ks[3], 1) }); n > 3 {
		t.Fatalf("With on 10 entries allocates %v times", n)
	}
}

// TestScaling checks that sparse edits and page seeks remain cheap as the
// map grows. The scale tier also exercises maps with a million entries.
func TestScaling(t *testing.T) {
	const small = 10
	const large = largestScale
	timeCheck := os.Getenv("PMAP_SCALE_TIME") == "1"
	t.Run("immutable update", func(t *testing.T) {
		scaletest.AssertScalingPrepared(t, func(n int) func() {
			m, ks := built(n)
			i := 0
			return func() {
				k := ks[i%n]
				i++
				_ = m.With(k+1, i)
				_ = m.Without(k)
			}
		}, scaletest.Options{Small: small, Large: large, TimeCheck: timeCheck, Bytes: &scaletest.Bound{Factor: 3, Log: 2}})
	})
	t.Run("builder edit and publish", func(t *testing.T) {
		scaletest.AssertScalingPrepared(t, func(n int) func() {
			m, ks := built(n)
			i := 0
			return func() {
				b := NewBuilder(m)
				b.Set(ks[i%n], -1)
				b.Delete(ks[(i+1)%n])
				_ = b.Map()
				i++
			}
		}, scaletest.Options{Small: small, Large: large, TimeCheck: timeCheck, Bytes: &scaletest.Bound{Factor: 3, Log: 2}})
	})
	t.Run("page and rank", func(t *testing.T) {
		scaletest.AssertScalingPrepared(t, func(n int) func() {
			m, ks := built(n)
			i := 0
			return func() {
				k := ks[i%n]
				i++
				rank, offset := m.Rank(k), 0
				for key := range m.After(k) {
					offset++
					if rankedKey, _ := m.At(rank + offset); rankedKey != key {
						t.Fatalf("At(%d) = %d, want %d", rank+offset, rankedKey, key)
					}
					if offset == 3 {
						break
					}
				}
			}
		}, scaletest.Options{Small: small, Large: large, TimeCheck: timeCheck, Allocs: &scaletest.Bound{}})
	})
	t.Run("diff one change", func(t *testing.T) {
		scaletest.AssertScalingPrepared(t, func(n int) func() {
			m, ks := built(n)
			changed := ks[n/2]
			next := m.With(changed, -1)
			return func() {
				compared := 0
				got := slices.Collect(Diff(m, next, func(a, b int) bool {
					compared++
					return a == b
				}))
				if compared > maxLeaf || !slices.Equal(got, []int64{changed}) {
					t.Fatalf("Diff = %v with %d comparisons", got, compared)
				}
			}
		}, scaletest.Options{Small: small, Large: large, TimeCheck: timeCheck, Bytes: &scaletest.Bound{Factor: 2, Log: 1}})
	})
}
