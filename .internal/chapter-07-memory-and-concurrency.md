# Chapter 7 — The Memory Store and Concurrency

## Chapter Goal

Every command ultimately reads or writes `Memory`. This chapter explains why shared state needs protection, how `sync.RWMutex` provides it, what "atomicity" means at the method level, and the class of bugs that emerge when you get it wrong.

---

## 7.1 Why Do We Need Locks?

When `server.go` accepts a new connection, it spawns a goroutine:

```go
go func(c net.Conn) {
    NewConnHandler(c, s.memory).Handle()
}(conn)
```

All goroutines share the same `*Memory` pointer. With 100 concurrent clients, 100 goroutines may call `mem.Get`, `mem.PutData`, `mem.Remove` simultaneously.

Go's `map` type is **not safe for concurrent read/write**. If two goroutines concurrently access a map — even one reading and one writing — the Go runtime detects it at runtime and panics with:

```
fatal error: concurrent map read and map write
```

(Or produces silently corrupt output if the race detector is not enabled. Always use `-race`.)

---

## 7.2 `sync.RWMutex` — Two Modes of Locking

```go
type Memory struct {
    mu             sync.RWMutex
    mainMemory     map[string]*ValueWrapper
    expiryMetadata map[string]*ExpiryMetadata
}
```

`sync.RWMutex` has two lock modes:

| Mode | Method | Who can hold it simultaneously |
|------|--------|-------------------------------|
| Read lock | `RLock()` / `RUnlock()` | Multiple goroutines, as long as no writer holds it |
| Write lock | `Lock()` / `Unlock()` | Exactly one goroutine; all readers must have released |

A cache server is **read-heavy**. Allowing multiple `GET` requests to run simultaneously is a significant throughput gain. Write locks are reserved for mutations (`SET`, `DEL`, `INCR`, `FLUSHALL`).

### The two rules

1. Acquire the appropriate lock **before** accessing the maps.
2. **Always** release it — use `defer` immediately after acquiring.

```go
func (m *Memory) Get(key string) *ValueWrapper {
    m.mu.RLock()
    defer m.mu.RUnlock()   // ← releases when Get returns, regardless of how
    return m.mainMemory[key]
}

func (m *Memory) PutData(key string, value *ValueWrapper) error {
    m.mu.Lock()
    defer m.mu.Unlock()
    m.mainMemory[key] = value
    return nil
}
```

### `defer` is not optional

Without `defer`:

```go
func (m *Memory) badGet(key string) *ValueWrapper {
    m.mu.RLock()
    v := m.mainMemory[key]
    m.mu.RUnlock()   // ← if a panic happens above, this never runs → deadlock
    return v
}
```

With `defer`, the unlock is registered as a deferred call before any error can occur. If the function panics, deferred calls still run. The lock is always released.

---

## 7.3 The Full Set of Memory Methods

| Method | Lock | Purpose |
|--------|------|---------|
| `PutData` | Write | Store a value |
| `PutExpiryData` | Write | Store expiry metadata |
| `Has` | Read | Test key existence |
| `Get` | Read | Fetch a value |
| `GetExpMd` | Read | Fetch expiry metadata |
| `Remove` | Write | Delete key and expiry |
| `FullFlush` | Write | Delete everything |
| `GetMainMemorySnapshot` | Read | Copy the value map |
| `GetExpiryMetadataSnapshot` | Read | Copy the expiry map |
| `SetMainMemory` | Write | Replace the value map |
| `SetExpiryMetadata` | Write | Replace the expiry map |
| `GetWithExpiry` | Read | Fetch value and expiry atomically |
| `PutDataWithExpiry` | Write | Store value and expiry atomically |
| `HasMany` | Read | Count how many of N keys exist |
| `RemoveMany` | Write | Delete N keys |
| `SnapshotBoth` | Read | Copy both maps atomically |

Notice the two groups at the bottom (the atomic methods). They were added to fix concurrency bugs. Understanding why they are necessary is the point of the next two sections.

---

## 7.4 TOCTOU — The Time-of-Check to Time-of-Use Race

Consider the original `GET` implementation:

```go
// BUGGY — two separate lock acquisitions
obj := mem.Get(key)       // RLock → RUnlock
expMd := mem.GetExpMd(key) // RLock → RUnlock  ← window here
```

Between the first `RUnlock` and the second `RLock`, another goroutine could call `DEL key`. The write lock is free — nobody holds any lock in that window. After the delete:

- `obj` is non-nil (captured before the delete)
- `mem.GetExpMd(key)` returns `nil` (key was deleted)
- GET returns the value as if it were non-expiring — incorrect for a key that was just deleted

This is a **TOCTOU race** (Time-of-Check to Time-of-Use). The check (`mem.Get`) and the use (`mem.GetExpMd`) are separated by a window where the world can change.

### The fix: `GetWithExpiry`

```go
// core/memory.go
func (m *Memory) GetWithExpiry(key string) (*ValueWrapper, *ExpiryMetadata) {
    m.mu.RLock()
    defer m.mu.RUnlock()
    return m.mainMemory[key], m.expiryMetadata[key]   // both reads inside one lock
}
```

Both map lookups happen inside a single `RLock`. No goroutine can mutate either map between the two reads. The result is a consistent snapshot.

---

## 7.5 The Partial-Write Window

Original `SET` helper:

```go
// BUGGY — value present before expiry metadata
mem.PutData(key, vw)      // Lock → Unlock — key now visible to GET
// ← window: concurrent GET sees key without expiry → never-expires behaviour
mem.PutExpiryData(key, em) // Lock → Unlock — expiry now stored
```

Between PutData and PutExpiryData, a concurrent GET finds the key with no expiry metadata. Since `expMd == nil`, the check `expMd != nil && hasExpired(expMd)` is `false`, and the key appears to have no TTL — even if `SET key value EX 1` was the command.

### The fix: `PutDataWithExpiry`

```go
func (m *Memory) PutDataWithExpiry(key string, value *ValueWrapper, em *ExpiryMetadata) error {
    m.mu.Lock()
    defer m.mu.Unlock()
    m.mainMemory[key] = value
    m.expiryMetadata[key] = em   // both writes inside one lock
    return nil
}
```

Another goroutine either sees both maps with the new key, or neither. There is no in-between state.

---

## 7.6 N Locks vs One Lock — EXISTS and DEL

Original `EXISTS`:

```go
// BUGGY — N read-lock acquisitions
for _, key := range c.Base.Args {
    if mem.Has(key) {   // RLock → RUnlock per key
        count++
    }
}
```

With 100 keys, this is 100 lock acquisitions. Between each acquisition, writers can run. The count is computed over a *series of inconsistent snapshots* — a key visible during the first read may be deleted before the tenth.

Additionally, 100 mutex round-trips is pure overhead: each `RLock/RUnlock` pair involves a memory fence instruction and potential cache invalidation.

### The fix: `HasMany`

```go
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
```

One lock, N reads, one unlock. The count is computed over a single consistent snapshot. `RemoveMany` applies the same principle to DEL.

---

## 7.7 Detecting Races: The Go Race Detector

```bash
go test ./... -race
```

The `-race` flag instruments the binary to track every memory access. If two goroutines access the same memory location concurrently and at least one access is a write, it reports:

```
==================
WARNING: DATA RACE
Write at 0x... by goroutine 7:
  github.com/rxrav/ezcache-go/core.(*Memory).PutData(...)
      core/memory.go:24

Previous read at 0x... by goroutine 12:
  github.com/rxrav/ezcache-go/core.(*Memory).Get(...)
      core/memory.go:42
==================
```

The race detector has near-zero false positives. A test suite that passes with `-race` is meaningfully more trustworthy than one that only passes without it.

**Exercise**: Temporarily remove the mutex from `Memory`. Run `go test ./... -race`. Observe the cascading race reports.

---

## 7.8 Lock Granularity Trade-offs

This project uses one `RWMutex` for the entire `Memory`. There are finer alternatives:

### Option A: Global single `Mutex`
Simplest. All operations serialised. No reader parallelism. Fine for very low throughput.

### Option B: `sync.RWMutex` on the struct (what we use)
All reads run in parallel. Writes are exclusive. Good balance for read-heavy workloads.

### Option C: Per-key `sync.Mutex`
Operations on different keys could run in parallel. But you need a second mutex to protect the per-key mutex map, and storing a mutex per key wastes memory. Almost never the right choice.

### Option D: `sync.Map`
Go's built-in sharded map. Good for cases where the key set is stable and mostly read. Our use case involves frequent writes and needs the two-map atomicity (`GetWithExpiry`, `SnapshotBoth`) that `sync.Map` does not provide.

For a learning Redis implementation, Option B is correct.

---

## 7.9 Snapshots — Consistent Copy Under Lock

For persistence (Chapter 10), we need to copy both maps to JSON. The snapshot must be **consistent** — a key present in the memory snapshot must have its expiry in the expiry snapshot (or neither should be there).

```go
// core/memory.go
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
```

Both maps are cloned under a single `RLock`. The snapshot is a consistent point-in-time view. After `SnapshotBoth` returns, the lock is released and commands can proceed — the snapshot is a separate copy, not a live view of the maps.

---

## Exercises

1. Remove the mutex from `Memory`. Write a test that spawns 50 goroutines, each calling `INCR counter` 200 times through `CommandHandler`. The final value should be 10,000. Run with `go test -race`. Observe the data race and wrong final value.

2. Restore the mutex. Run the same test. Verify the final value is exactly 10,000. Does it pass `-race`?

3. The current `LPUSH` calls `mem.Has(key)` and `mem.Get(key)` as two separate operations. Without a bulk method, describe the race window. What command could a concurrent goroutine issue between those two calls that would cause incorrect behaviour?

4. Design a `GetAndRemove(key string)` method on `Memory` that atomically fetches and deletes a key. Write the implementation and a test. Explain why two separate calls (`Get` then `Remove`) would be incorrect.
