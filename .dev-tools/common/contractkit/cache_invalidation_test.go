package contractkit

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

type versionedStore struct {
	version int
	items   []string
	cachedV int
	cached  string
}

func (s *versionedStore) appendImmutable(v string) {
	next := make([]string, len(s.items)+1)
	copy(next, s.items)
	next[len(s.items)] = v
	s.items = next
	s.version++
}

func (s *versionedStore) readDerived() (CacheSnapshot, error) {
	if s.cachedV != s.version {
		s.cached = strings.Join(s.items, "|")
		s.cachedV = s.version
	}
	return CacheSnapshot{
		Token: fmt.Sprintf("v%d", s.version),
		Value: s.cached,
	}, nil
}

// buggyInPlaceStore mutates slice elements in place while keying its cache on the
// unchanged container pointer — reproducing the classic stale-cache anti-pattern.
type buggyInPlaceStore struct {
	items   []string
	lastKey string
	cached  string
}

func (b *buggyInPlaceStore) mutateInPlace(idx int, val string) {
	b.items[idx] = val
}

func (b *buggyInPlaceStore) readDerived() (CacheSnapshot, error) {
	key := fmt.Sprintf("ptr:%p:len:%d", b, len(b.items))
	if b.lastKey != key {
		b.cached = strings.Join(b.items, "|")
		b.lastKey = key
	}
	return CacheSnapshot{Token: key, Value: b.cached}, nil
}

func TestVerifyCacheInvalidationPositiveAndSequence(t *testing.T) {
	store := &versionedStore{version: 1, items: []string{"init"}}

	err := VerifyCacheInvalidation(CacheInvalidationAdapter{
		ReadDerived: store.readDerived,
		Steps: []CacheMutationStep{
			{
				Name:            "append-alpha",
				Mutate:          func() error { store.appendImmutable("alpha"); return nil },
				ExpectSubstring: "alpha",
			},
			{
				Name:            "append-beta",
				Mutate:          func() error { store.appendImmutable("beta"); return nil },
				ExpectSubstring: "beta",
			},
		},
	})
	if err != nil {
		t.Fatalf("clean versioned store should pass VerifyCacheInvalidation, got: %v", err)
	}

	// Deterministic randomized multi-step sequence check.
	seqStore := &versionedStore{version: 1, items: []string{"seed"}}
	err = VerifyCacheInvalidationSequence(20261225, 12, seqStore.readDerived, []func(*rand.Rand) CacheMutationStep{
		func(rng *rand.Rand) CacheMutationStep {
			tok := fmt.Sprintf("item-%d", rng.IntN(100000))
			return CacheMutationStep{
				Name:            "add-" + tok,
				Mutate:          func() error { seqStore.appendImmutable(tok); return nil },
				ExpectSubstring: tok,
			}
		},
	})
	if err != nil {
		t.Fatalf("clean versioned store should pass sequence check, got: %v", err)
	}
}

func TestVerifyCacheInvalidationNegativeProofs(t *testing.T) {
	t.Run("catches in-place mutation with unchanged reference-keyed cache", func(t *testing.T) {
		buggy := &buggyInPlaceStore{items: []string{"old-val"}}
		err := VerifyCacheInvalidation(CacheInvalidationAdapter{
			ReadDerived: buggy.readDerived,
			Steps: []CacheMutationStep{
				{
					Name:            "overwrite-in-place",
					Mutate:          func() error { buggy.mutateInPlace(0, "new-val"); return nil },
					ExpectSubstring: "new-val",
				},
			},
		})
		if err == nil {
			t.Fatal("expected buggy in-place mutating store to fail VerifyCacheInvalidation")
		}
	})

	t.Run("catches value update without invalidation token change", func(t *testing.T) {
		val := "v1"
		err := VerifyCacheInvalidation(CacheInvalidationAdapter{
			ReadDerived: func() (CacheSnapshot, error) {
				return CacheSnapshot{Token: "static-ref", Value: val}, nil
			},
			Steps: []CacheMutationStep{
				{
					Name:            "mutate-value-only",
					Mutate:          func() error { val = "v2"; return nil },
					ExpectSubstring: "v2",
				},
			},
		})
		if err == nil {
			t.Fatal("expected unchanged cache token to fail VerifyCacheInvalidation")
		}
	})

	t.Run("catches token bump with stale cached value", func(t *testing.T) {
		ver := 1
		err := VerifyCacheInvalidation(CacheInvalidationAdapter{
			ReadDerived: func() (CacheSnapshot, error) {
				return CacheSnapshot{Token: fmt.Sprintf("v%d", ver), Value: "stale-view"}, nil
			},
			Steps: []CacheMutationStep{
				{
					Name:   "bump-token-only",
					Mutate: func() error { ver++; return nil },
				},
			},
		})
		if err == nil {
			t.Fatal("expected stale cached value to fail VerifyCacheInvalidation")
		}
	})

	t.Run("rejects invalid adapter definition", func(t *testing.T) {
		if err := VerifyCacheInvalidation(CacheInvalidationAdapter{}); err == nil {
			t.Fatal("expected error for empty CacheInvalidationAdapter")
		}
	})
}
