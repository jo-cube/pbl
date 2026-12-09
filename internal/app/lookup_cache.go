package app

import (
	"bytes"
	"errors"

	"github.com/jo-cube/pbl/internal/store"
)

const (
	lookupCacheBytes   = 8 << 20
	lookupCacheEntries = 8 * 1024
	lookupCacheEntry   = lookupCacheBytes / 64
	lookupCacheSample  = 1024
	lookupCacheRepeats = lookupCacheSample / 16
)

type lookupResult struct {
	value []byte
	found bool
}

type lookupCache struct {
	entries  map[string]lookupResult
	bytes    int
	sampled  int
	repeats  int
	disabled bool
}

func (c *lookupCache) lookup(key []byte) (lookupResult, bool) {
	if c.disabled {
		return lookupResult{}, false
	}
	result, ok := c.entries[string(key)]
	if c.sampled < lookupCacheSample {
		c.sampled++
		if ok {
			c.repeats++
		}
		// Stop after the early sample if fewer than one in sixteen lookups
		// reused a retained result. Release the map and bypass later lookups.
		if c.sampled == lookupCacheSample && c.repeats < lookupCacheRepeats {
			c.disabled = true
			c.entries = nil
			c.bytes = 0
		}
	}
	return result, ok
}

func (c *lookupCache) remember(key, value []byte, found bool) {
	size := len(key) + len(value)
	if c.disabled || size > lookupCacheEntry || size > lookupCacheBytes-c.bytes || len(c.entries) >= lookupCacheEntries {
		return
	}
	if _, ok := c.entries[string(key)]; ok {
		return
	}
	if c.entries == nil {
		c.entries = make(map[string]lookupResult)
	}
	c.entries[string(key)] = lookupResult{value: bytes.Clone(value), found: found}
	c.bytes += size
}

func (c *lookupCache) get(s *store.Store, collection string, key []byte) ([]byte, error) {
	if result, ok := c.lookup(key); ok {
		if !result.found {
			return nil, store.ErrNotFound
		}
		return result.value, nil
	}
	value, err := s.Get(collection, key)
	if err == nil || errors.Is(err, store.ErrNotFound) {
		c.remember(key, value, err == nil)
	}
	return value, err
}

func (c *lookupCache) has(s *store.Store, collection string, key []byte) (bool, error) {
	if result, ok := c.lookup(key); ok {
		return result.found, nil
	}
	found, err := s.Has(collection, key)
	if err == nil {
		c.remember(key, nil, found)
	}
	return found, err
}
