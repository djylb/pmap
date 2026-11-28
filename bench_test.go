package pmap

import (
	"fmt"
	"testing"
)

func BenchmarkMap(b *testing.B) {
	for _, n := range []int{10, largestScale} {
		m, ks := built(n)
		b.Run(fmt.Sprintf("Get/%d", n), func(b *testing.B) {
			for i := 0; b.Loop(); i++ {
				m.Get(ks[i%n])
			}
		})
		b.Run(fmt.Sprintf("With/%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				m.With(ks[i%n]+1, i)
			}
		})
		b.Run(fmt.Sprintf("All/%d", n), func(b *testing.B) {
			for b.Loop() {
				for range m.All() {
				}
			}
		})
		b.Run(fmt.Sprintf("Builder/%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				x := NewBuilder(Map[int64, int]{})
				for i, k := range ks {
					x.Set(k, i)
				}
				_ = x.Map()
			}
		})
	}
}
