package pmap

import (
	"fmt"
	"math"
	"slices"
	"testing"
)

func TestUint64Keys(t *testing.T) {
	want := []byte("head\x01\x02\x03\x04\x05\x06\x07\x08")
	if got := AppendUint64Key([]byte("head"), 0x0102030405060708); !slices.Equal(got, want) {
		t.Fatalf("AppendUint64Key = %x, want %x", got, want)
	}
	if got := Uint64Key(0x0102030405060708, "\x00tail"); got != "\x01\x02\x03\x04\x05\x06\x07\x08\x00tail" {
		t.Fatalf("Uint64Key = %q", got)
	}
	numbers := []uint64{0, 1, 255, 256, 1 << 63, math.MaxUint64}
	keys := make([]string, 0, 2*len(numbers))
	for _, key := range numbers {
		keys = append(keys, Uint64Key(key, ""), Uint64Key(key, "\xff"))
	}
	if !slices.IsSorted(keys) {
		t.Fatalf("Uint64Key encodings are out of order: %q", keys)
	}
}

func TestPrefix(t *testing.T) {
	type key string
	m := Of(map[key]int{"": 0, "a": 1, "ab": 2, "ab\xff": 3, "b": 4, "\xff": 5, "\xff\x00": 6})
	for _, test := range []struct {
		prefix key
		want   []key
	}{
		{"", []key{"", "a", "ab", "ab\xff", "b", "\xff", "\xff\x00"}},
		{"a", []key{"a", "ab", "ab\xff"}},
		{"\xff", []key{"\xff", "\xff\x00"}},
		{"ac", nil},
	} {
		if got := slices.Collect(keys(Prefix(m, test.prefix))); !slices.Equal(got, test.want) {
			t.Fatalf("Prefix(%q) = %q, want %q", test.prefix, got, test.want)
		}
	}
	var empty Map[key, int]
	for range Prefix(empty, "a") {
		t.Fatal("Prefix yielded an entry from an empty map")
	}
	for k, v := range Prefix(m, "a") {
		if k != "a" || v != 1 {
			t.Fatalf("first entry = %q, %d", k, v)
		}
		break
	}
}

func TestPrefixAcrossLeaves(t *testing.T) {
	var b Builder[string, int]
	want := make([]string, 0, 2*maxLeaf)
	for i := range 2 * maxLeaf {
		b.Set(fmt.Sprintf("a%03d", i), i)
		k := fmt.Sprintf("prefix/%03d", i)
		b.Set(k, i)
		want = append(want, k)
	}
	b.Set("q", 0)
	seq := Prefix(b.Map(), "prefix")
	if got := slices.Collect(keys(seq)); !slices.Equal(got, want) {
		t.Fatalf("Prefix = %q, want %q", got, want)
	}
	calls := 0
	seq(func(string, int) bool {
		calls++
		return false
	})
	if calls != 1 {
		t.Fatalf("Prefix yielded %d entries after early stop", calls)
	}
}
