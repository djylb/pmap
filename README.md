# pmap

Persistent ordered maps and sets for Go 1.27 or newer. Build an immutable
version, share it with readers, and derive new versions by copying only the nodes
that change. The root package has no third-party runtime dependencies.

```go
base := pmap.Of(map[string]int{"apple": 2, "pear": 3})
next := base.With("apple", 4).With("lime", 1)

for fruit, quantity := range next.After("apple") {
    fmt.Println(fruit, quantity) // lime 1, then pear 3
}
for fruit := range pmap.Diff(base, next, func(old, current int) bool {
    return old == current
}) {
    fmt.Println(fruit) // apple, then lime
}
```

Import the package as `github.com/djylb/pmap`.

- `With` and `Without` return a new map or set. The zero value is empty.
- `All` and `Keys` scan in ascending order. `Backward` scans in descending
  order. `After` and `Before` start strictly beyond a key, including when it
  is absent. Stop any traversal with `break`.
- `Rank` counts keys strictly below its argument even when that key is
  absent. `At` indexes by rank and panics if the index is out of bounds.
  `Min` and `Max` return the first and last map entries along with a presence
  flag. `Set[K]` uses the same key ordering and `Count` counts keys in a
  half-open interval.
- Lookups, point edits, rank queries, and iterator seeks take at most
  logarithmic time. A scan adds time proportional to the entries visited.
  `Diff` and `DiffEntries` walk two versions in key order and skip shared
  nodes without calling the equality function. An equality function that
  always returns false treats each common key outside shared nodes as a change.
  `DiffEntries` also yields the old and current values and their presence flags.
  The work follows changed paths on closely related versions and can be
  linear on independently built maps. `MapEqual` and `Equal` compare map
  and set contents, respectively, skipping shared nodes. `DiffContent`
  returns a labeled error with the size mismatch or first differing entry.
  Use `errors.Is(err, pmap.ErrContentMismatch)` to check for a mismatch.
- Keys follow `cmp.Compare`. For floating-point keys all NaNs are treated as
  one key before negative infinity, and positive and negative zero are
  equivalent. Replacing an equivalent key retains the original key.
- Published maps and sets can be shared with concurrent readers and writers
  deriving independent versions. Values are shallow copies. If a value
  references mutable data, synchronize access or store an immutable value.

## Prefix queries

`Prefix` seeks directly to matching string keys and yields them in ascending
order, including a key equal to the prefix. An empty prefix scans the whole map.

`Uint64Key` combines a numeric key and a string suffix. Its fixed-width binary
prefix preserves unsigned numeric order. Use `AppendUint64Key` to append the
same encoding when building a key in a byte buffer.

```go
items := pmap.Of(map[string]string{
    pmap.Uint64Key(7, "apple"): "apples",
    pmap.Uint64Key(7, "pear"):  "pears",
    pmap.Uint64Key(9, "lime"):  "limes",
})
for _, item := range pmap.Prefix(items, pmap.Uint64Key(7, "")) {
    fmt.Println(item) // apples, then pears
}
```

## Batch edits

```go
var b pmap.Builder[string, int]
b.Set("apple", 4)
b.Set("pear", 3)
b.Delete("pear")
next := b.Map()
b.Set("lime", 1) // next stays the same
```

Use a zero-value `Builder` or `SetBuilder` to start empty. Start from a
published version with `NewBuilder` or `NewSetBuilder`. Add keys with
`SetBuilder.Add`. Each builder needs exclusive access and must not be copied
after first use. Its iterators
read the state at traversal start. Keep the builder unchanged until the
traversal returns, or publish a version and iterate on that version.

## Tests for maintainers

```sh
go test -race -timeout=120s ./...
go test -tags scale -timeout=120s -run '^TestScaling$' ./...
PMAP_SCALE_TIME=1 go test -tags scale -timeout=120s -run '^TestScaling$' ./...
```

The scale tag exercises about a million entries. Allocation growth is checked
by default. Enable timing assertions on a quiet host.
