package pmap_test

import (
	"fmt"
	"slices"

	"github.com/djylb/pmap"
)

func ExampleMap() {
	base := pmap.Of(map[string]int{"apple": 2, "pear": 3})
	next := base.With("apple", 4).With("lime", 1)
	for fruit, qty := range next.After("apple") {
		fmt.Println(fruit, qty)
	}
	oldQty, _ := base.Get("apple")
	fmt.Println("original apples:", oldQty)
	// Output:
	// lime 1
	// pear 3
	// original apples: 2
}

func ExampleBuilder() {
	var b pmap.Builder[int, string]
	b.Set(2, "draft")
	first := b.Map()
	b.Set(2, "ready")
	b.Set(1, "queued")
	next := b.Map()
	fmt.Println(slices.Collect(first.Keys()))
	fmt.Println(slices.Collect(next.Keys()))
	// Output:
	// [2]
	// [1 2]
}

func ExampleDiff() {
	before := pmap.Of(map[string]int{"apple": 2, "pear": 3})
	after := before.With("apple", 3).Without("pear").With("lime", 1)
	for key := range pmap.Diff(before, after, func(old, current int) bool { return old == current }) {
		fmt.Println(key)
	}
	// Output:
	// apple
	// lime
	// pear
}

func ExampleSet() {
	var b pmap.SetBuilder[int64]
	for _, key := range []int64{60, 10, 20, 40, 20} {
		b.Add(key)
	}
	set := b.Set()
	fmt.Println(set.Rank(40))
	fmt.Println(set.Count(20, 60))
	fmt.Println(set.At(1))
	// Output:
	// 2
	// 2
	// 20
}

func ExamplePrefix() {
	items := pmap.Of(map[string]string{
		pmap.Uint64Key(7, "apple"): "apples",
		pmap.Uint64Key(7, "pear"):  "pears",
		pmap.Uint64Key(9, "lime"):  "limes",
	})
	for _, item := range pmap.Prefix(items, pmap.Uint64Key(7, "")) {
		fmt.Println(item)
	}
	// Output:
	// apples
	// pears
}
