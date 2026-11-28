package pmap

import (
	"encoding/binary"
	"iter"
	"strings"
)

// AppendUint64Key appends the eight-byte big-endian encoding of key to dst.
// The encodings sort lexicographically in the same order as the numbers.
func AppendUint64Key(dst []byte, key uint64) []byte {
	return binary.BigEndian.AppendUint64(dst, key)
}

// Uint64Key returns a string with the eight-byte big-endian encoding of key
// followed by suffix. The numeric component sorts before the suffix.
func Uint64Key(key uint64, suffix string) string {
	var buf [8]byte
	return string(AppendUint64Key(buf[:0], key)) + suffix
}

// Prefix yields the entries whose string keys begin with prefix in ascending
// key order. It includes an exact match. An empty prefix yields every entry.
func Prefix[K ~string, V any](m Map[K, V], prefix K) iter.Seq2[K, V] {
	if prefix == "" {
		return m.All()
	}
	return func(yield func(K, V) bool) {
		if m.root != nil {
			ascend(m.root, prefix, seekAtOrAfter, func(k K, v V) bool {
				return strings.HasPrefix(string(k), string(prefix)) && yield(k, v)
			})
		}
	}
}
