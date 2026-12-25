// Package once contains helpers for constructing type-safe, concurrency-safe
// values that are only ever initialized once, and can potentially return an
// error.
package once

import "sync"

// Map is a type-safe and concurrency-safe implementation of a map where each
// entry is initialized a single time.
type Map[K comparable, V any] interface {
	// Set initializes the key K at most one time, and returns the result.
	Set(K, func() (*V, error)) (*V, error)
	// Get returns the initialization result associated with the key K.
	// If K has not yet been initialized, the result will be (<nil>, <nil>).
	Get(K) (*V, error)
}

// NewMap returns a [Map], a type-safe and concurrency-safe implementation of a
// map where each entry is initialized a single time.
func NewMap[K comparable, V any]() Map[K, V] {
	return &smap[K, V]{}
}

type entry[V any] struct {
	done     chan struct{}
	data     *V
	err      error
	panicked bool
}

type smap[K comparable, V any] struct {
	entries sync.Map // map[K]*entry[V]
}

func (sm *smap[K, V]) Set(key K, f func() (*V, error)) (*V, error) {
	for {
		e := &entry[V]{done: make(chan struct{})}
		raw, loaded := sm.entries.LoadOrStore(key, e)
		existing := raw.(*entry[V])
		if loaded {
			<-existing.done
			if existing.panicked {
				continue
			}
			return existing.data, existing.err
		}

		completed := false
		func() {
			defer func() {
				if !completed {
					e.panicked = true
					sm.entries.CompareAndDelete(key, e)
				}
				close(e.done)
			}()
			e.data, e.err = f()
			completed = true
		}()
		return e.data, e.err
	}
}

func (sm *smap[K, V]) Get(key K) (*V, error) {
	raw, ok := sm.entries.Load(key)
	if !ok {
		return nil, nil
	}
	e := raw.(*entry[V])
	<-e.done
	if e.panicked {
		return nil, nil
	}
	return e.data, e.err
}
