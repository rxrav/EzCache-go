package core

import (
	"fmt"
	"sync"
)

// Memory is the thread-safe in-memory store.
type Memory struct {
	mu             sync.RWMutex
	mainMemory     map[string]*ValueWrapper
	expiryMetadata map[string]*ExpiryMetadata
}

func NewMemory() *Memory {
	return &Memory{
		mainMemory:     make(map[string]*ValueWrapper),
		expiryMetadata: make(map[string]*ExpiryMetadata),
	}
}

func (m *Memory) PutData(key string, value *ValueWrapper) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mainMemory[key] = value
	return nil
}

func (m *Memory) PutExpiryData(key string, em *ExpiryMetadata) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expiryMetadata[key] = em
}

func (m *Memory) Has(key string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.mainMemory[key]
	return ok
}

func (m *Memory) Get(key string) *ValueWrapper {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.mainMemory[key]
}

func (m *Memory) Remove(key string) *ValueWrapper {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.mainMemory[key]
	delete(m.mainMemory, key)
	delete(m.expiryMetadata, key)
	return v
}

func (m *Memory) FullFlush() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mainMemory = make(map[string]*ValueWrapper)
	m.expiryMetadata = make(map[string]*ExpiryMetadata)
}

func (m *Memory) GetExpMd(key string) *ExpiryMetadata {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.expiryMetadata[key]
}

func (m *Memory) GetMainMemorySnapshot() map[string]*ValueWrapper {
	m.mu.RLock()
	defer m.mu.RUnlock()
	snap := make(map[string]*ValueWrapper, len(m.mainMemory))
	for k, v := range m.mainMemory {
		snap[k] = v
	}
	return snap
}

func (m *Memory) GetExpiryMetadataSnapshot() map[string]*ExpiryMetadata {
	m.mu.RLock()
	defer m.mu.RUnlock()
	snap := make(map[string]*ExpiryMetadata, len(m.expiryMetadata))
	for k, v := range m.expiryMetadata {
		snap[k] = v
	}
	return snap
}

func (m *Memory) SetMainMemory(mm map[string]*ValueWrapper) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if mm == nil {
		m.mainMemory = make(map[string]*ValueWrapper)
	} else {
		m.mainMemory = mm
	}
}

func (m *Memory) SetExpiryMetadata(em map[string]*ExpiryMetadata) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if em == nil {
		m.expiryMetadata = make(map[string]*ExpiryMetadata)
	} else {
		m.expiryMetadata = em
	}
}

// GetWithExpiry returns the value and its expiry metadata in a single read-lock,
// eliminating the TOCTOU race between separate Get and GetExpMd calls.
func (m *Memory) GetWithExpiry(key string) (*ValueWrapper, *ExpiryMetadata) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.mainMemory[key], m.expiryMetadata[key]
}

// PutDataWithExpiry stores a value and its expiry metadata under a single write-lock,
// preventing any window where the key exists without expiry metadata.
func (m *Memory) PutDataWithExpiry(key string, value *ValueWrapper, em *ExpiryMetadata) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mainMemory[key] = value
	m.expiryMetadata[key] = em
	return nil
}

// HasMany counts how many of the given keys exist under a single read-lock.
func (m *Memory) HasMany(keys []string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	count := 0
	for _, k := range keys {
		if _, ok := m.mainMemory[k]; ok {
			count++
		}
	}
	return count
}

// RemoveMany deletes all given keys under a single write-lock and returns
// the number of keys that actually existed.
func (m *Memory) RemoveMany(keys []string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, k := range keys {
		if _, ok := m.mainMemory[k]; ok {
			delete(m.mainMemory, k)
			delete(m.expiryMetadata, k)
			count++
		}
	}
	return count
}

// SnapshotBoth returns copies of both maps under a single read-lock.
func (m *Memory) SnapshotBoth() (map[string]*ValueWrapper, map[string]*ExpiryMetadata) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	memSnap := make(map[string]*ValueWrapper, len(m.mainMemory))
	for k, v := range m.mainMemory {
		memSnap[k] = v
	}
	expSnap := make(map[string]*ExpiryMetadata, len(m.expiryMetadata))
	for k, v := range m.expiryMetadata {
		expSnap[k] = v
	}
	return memSnap, expSnap
}

// String implements Stringer for debug use only.
func (m *Memory) String() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return fmt.Sprintf("Memory{keys=%d}", len(m.mainMemory))
}
