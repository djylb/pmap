package pmap

import (
	"maps"
	"math/rand/v2"
	"testing"
)

// FuzzAuditVersions compares edits and retained snapshots with an independent
// Go-map model. The bounded input keeps the fuzz worker useful on small hosts.
func FuzzAuditVersions(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0, 1, 2, 2, 0, 0, 0, 1, 3, 4, 2, 4, 5, 1, 0})
	seed := make([]byte, 0, 3*128)
	for i := range 128 {
		seed = append(seed, 0, byte(i), byte(i+1))
	}
	f.Add(seed)
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1536 {
			data = data[:1536]
		}
		b := NewBuilder(Map[int64, int]{})
		modelNow := model{}
		versions := []version{{m: model{}}}
		r := rand.New(rand.NewPCG(11, 29))
		publish := func() version {
			v := version{p: b.Map(), m: maps.Clone(modelNow)}
			same(t, r, v.p, v.m)
			for _, old := range versions {
				same(t, r, old.p, old.m)
				diffSame(t, old, v)
				diffSame(t, v, old)
			}
			if len(versions) < 16 {
				versions = append(versions, v)
			}
			return v
		}
		for i := 0; i+2 < len(data); i += 3 {
			key, value := int64(int8(data[i+1])), int(int8(data[i+2]))
			switch data[i] % 6 {
			case 0:
				b.Set(key, value)
				modelNow[key] = value
			case 1:
				_, existed := modelNow[key]
				if b.Delete(key) != existed {
					t.Fatal("Delete returned an incorrect presence flag")
				}
				delete(modelNow, key)
			case 2:
				publish()
			case 3:
				publish()
				v := versions[int(data[i+1])%len(versions)]
				b = NewBuilder(v.p)
				modelNow = maps.Clone(v.m)
			case 4:
				v := publish()
				b = NewBuilder(v.p.With(key, value))
				modelNow[key] = value
			case 5:
				v := publish()
				b = NewBuilder(v.p.Without(key))
				delete(modelNow, key)
			}
		}
		publish()
	})
}
