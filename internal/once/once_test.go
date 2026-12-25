package once_test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/peterldowns/testy/assert"
	"github.com/peterldowns/testy/check"

	"github.com/peterldowns/pgtestdb/internal/once"
)

func TestMap(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	onceMap := once.NewMap[string, string]()
	key := "hello"
	assert.NoFailures(t, func() {
		val, err := onceMap.Get(key)
		check.Equal(t, nil, val)
		check.Equal(t, nil, err)
		check.Equal(t, int32(0), calls.Load())
	})

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			val, err := onceMap.Set(key, func() (*string, error) {
				calls.Add(1)
				val := "world"
				return &val, nil
			})
			check.Nil(t, err)
			if check.NotEqual(t, nil, val) {
				check.Equal(t, "world", *val)
			}
			check.Equal(t, int32(1), calls.Load())
		}()
	}
	wg.Wait()
	check.Equal(t, int32(1), calls.Load())
}

func TestMapCachesError(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	onceMap := once.NewMap[string, int]()
	expectedErr := errors.New("problem initializing")

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			val, err := onceMap.Set("k", func() (*int, error) {
				calls.Add(1)
				return nil, expectedErr
			})
			check.Equal(t, nil, val)
			check.True(t, errors.Is(err, expectedErr))
		}()
	}
	wg.Wait()
	check.Equal(t, int32(1), calls.Load())

	val, err := onceMap.Get("k")
	check.Equal(t, nil, val)
	check.True(t, errors.Is(err, expectedErr))
}

func TestMapPanicDoesNotPoisonKey(t *testing.T) {
	t.Parallel()
	onceMap := once.NewMap[string, string]()

	// Sequential: a panicking initializer must not poison the key to (nil, nil).
	var recovered any
	func() {
		defer func() {
			recovered = recover()
		}()
		_, _ = onceMap.Set("seq", func() (*string, error) {
			panic("boom")
		})
	}()
	check.Equal(t, any("boom"), recovered)

	val, err := onceMap.Get("seq")
	check.Equal(t, nil, val)
	check.Equal(t, nil, err)

	val, err = onceMap.Set("seq", func() (*string, error) {
		v := "ok"
		return &v, nil
	})
	check.Nil(t, err)
	if check.NotEqual(t, nil, val) {
		check.Equal(t, "ok", *val)
	}

	// Concurrent: a waiter blocked on a panicking initializer retries cleanly.
	started := make(chan struct{})
	release := make(chan struct{})
	panickerDone := make(chan any, 1)
	go func() {
		defer func() {
			panickerDone <- recover()
		}()
		_, _ = onceMap.Set("conc", func() (*string, error) {
			close(started)
			<-release
			panic("concurrent boom")
		})
	}()

	<-started
	waiterDone := make(chan struct{})
	var waiterVal *string
	var waiterErr error
	go func() {
		defer close(waiterDone)
		waiterVal, waiterErr = onceMap.Set("conc", func() (*string, error) {
			v := "recovered"
			return &v, nil
		})
	}()
	close(release)

	check.Equal(t, any("concurrent boom"), <-panickerDone)
	<-waiterDone
	check.Nil(t, waiterErr)
	if check.NotEqual(t, nil, waiterVal) {
		check.Equal(t, "recovered", *waiterVal)
	}

	val, err = onceMap.Get("conc")
	check.Nil(t, err)
	if check.NotEqual(t, nil, val) {
		check.Equal(t, "recovered", *val)
	}
}
