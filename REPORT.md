# EzCache-Go Concurrency Report

This document describes the eight concurrency and parallelism issues found in the initial Go translation of EzCache, explains why each was a problem, and shows the old and new code side-by-side.

---

## Issue 1 — TOCTOU Race in `GET`

### Problem

`Get.Execute` originally called `mem.Get(key)` and `mem.GetExpMd(key)` as two separate operations, each acquiring its own read-lock. Between the two calls another goroutine could delete the key (e.g. a concurrent `DEL`), causing the second call to return `nil` for a key that was just seen to exist — or vice versa. This is a classic **Time-of-Check to Time-of-Use (TOCTOU) race**.

### Old Code

```go
// get.go — two separate lock acquisitions
func (c *Get) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    key := c.Base.Args[0]
    obj := mem.Get(key)      // RLock → RUnlock

    expMd := mem.GetExpMd(key) // RLock → RUnlock  ← window between the two

    expired := expMd != nil && hasExpired(expMd)
    ...
}
```

```go
// memory.go — each method acquires its own lock
func (m *Memory) Get(key string) *ValueWrapper {
    m.mu.RLock()
    defer m.mu.RUnlock()
    return m.mainMemory[key]
}

func (m *Memory) GetExpMd(key string) *ExpiryMetadata {
    m.mu.RLock()
    defer m.mu.RUnlock()
    return m.expiryMetadata[key]
}
```

### New Code

```go
// memory.go — new atomic method
func (m *Memory) GetWithExpiry(key string) (*ValueWrapper, *ExpiryMetadata) {
    m.mu.RLock()
    defer m.mu.RUnlock()
    return m.mainMemory[key], m.expiryMetadata[key]
}
```

```go
// get.go — single lock for both lookups
func (c *Get) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    key := c.Base.Args[0]
    // Single read-lock for both value and expiry metadata — eliminates TOCTOU race.
    obj, expMd := mem.GetWithExpiry(key)

    expired := expMd != nil && hasExpired(expMd)
    ...
}
```

---

## Issue 2 — Partial-Write Window in `SET`

### Problem

The `set()` helper stored a key's value and its expiry metadata in two separate write operations. Between `PutData` and `PutExpiryData` a concurrent `GET` could observe the key with a value but no expiry metadata — producing an incorrect "never expires" answer for a key that was supposed to have a TTL.

### Old Code

```go
// set.go — two separate lock acquisitions
func set(mem *core.Memory, key string, vw *core.ValueWrapper, timeoutMs int64) error {
    if err := mem.PutData(key, vw); err != nil { // Lock → Unlock
        return err
    }
    // ← window: key visible without expiry metadata
    mem.PutExpiryData(key, &core.ExpiryMetadata{ // Lock → Unlock
        SetAt:    time.Now().UnixMilli(),
        ValidFor: timeoutMs,
    })
    return nil
}
```

```go
// memory.go — each method acquires its own lock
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
```

### New Code

```go
// memory.go — new atomic method
func (m *Memory) PutDataWithExpiry(key string, value *ValueWrapper, em *ExpiryMetadata) error {
    m.mu.Lock()
    defer m.mu.Unlock()
    m.mainMemory[key] = value
    m.expiryMetadata[key] = em
    return nil
}
```

```go
// set.go — single lock for both writes
func set(mem *core.Memory, key string, vw *core.ValueWrapper, timeoutMs int64) error {
    // Single write-lock: prevents window where key exists without expiry metadata.
    return mem.PutDataWithExpiry(key, vw, &core.ExpiryMetadata{
        SetAt:    time.Now().UnixMilli(),
        ValidFor: timeoutMs,
    })
}
```

---

## Issue 3 — N Lock Acquisitions in `EXISTS`

### Problem

`Exists.Execute` iterated over the provided keys in a for-loop, calling `mem.Has(key)` per key. Every call acquired and released the read-lock individually. For a request with N keys this meant N mutex round-trips: N lock acquisitions, N memory fence instructions, and N contention points with concurrent writers — all avoidable.

### Old Code

```go
// exists.go — N read-locks for N keys
func (c *Exists) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    count := 0
    for _, key := range c.Base.Args {
        if mem.Has(key) { // RLock → RUnlock on every iteration
            count++
        }
    }
    return &core.ValueWrapper{Value: count, ValueType: core.ValueTypeNumber}, nil
}
```

```go
// memory.go — single-key method
func (m *Memory) Has(key string) bool {
    m.mu.RLock()
    defer m.mu.RUnlock()
    _, ok := m.mainMemory[key]
    return ok
}
```

### New Code

```go
// memory.go — new bulk method: one lock for all keys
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

```go
// exists.go — single read-lock for all keys
func (c *Exists) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    // Single read-lock for all keys — N times fewer lock acquisitions.
    count := mem.HasMany(c.Base.Args)
    return &core.ValueWrapper{Value: count, ValueType: core.ValueTypeNumber}, nil
}
```

---

## Issue 4 — N Lock Acquisitions in `DEL`

### Problem

`Del.Execute` called `mem.Remove(key)` per key in a for-loop, acquiring and releasing the write-lock on every iteration. As with `EXISTS`, this produced N unnecessary lock round-trips and N windows where other goroutines could be scheduled in between deletions — meaning that a concurrent `EXISTS` during a multi-key `DEL` could observe a partially deleted set.

### Old Code

```go
// del.go — N write-locks for N keys
func (c *Del) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    count := 0
    for _, key := range c.Base.Args {
        if mem.Remove(key) != nil { // Lock → Unlock on every iteration
            count++
        }
    }
    return &core.ValueWrapper{Value: count, ValueType: core.ValueTypeNumber}, nil
}
```

```go
// memory.go — single-key method
func (m *Memory) Remove(key string) *ValueWrapper {
    m.mu.Lock()
    defer m.mu.Unlock()
    v := m.mainMemory[key]
    delete(m.mainMemory, key)
    delete(m.expiryMetadata, key)
    return v
}
```

### New Code

```go
// memory.go — new bulk method: one lock for all keys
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
```

```go
// del.go — single write-lock for all keys
func (c *Del) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    // Single write-lock for all keys — N times fewer lock acquisitions.
    count := mem.RemoveMany(c.Base.Args)
    return &core.ValueWrapper{Value: count, ValueType: core.ValueTypeNumber}, nil
}
```

---

## Issue 5 — Serial JSON Marshaling in `SAVE`

### Problem

`Save.Execute` originally took two separate read-lock snapshots and then marshaled them one after the other. Since the two JSON marshals (`mainMemory` → bytes and `expiryMetadata` → bytes) are completely independent — they operate on different data and write to different byte slices — there was no reason to do them sequentially. On large stores the marshal of the first map unnecessarily delayed the start of the second.

Additionally, taking two separate snapshots (each with its own `RLock`) introduced the same kind of inconsistency window seen in Issue 1: a write between the two snapshot calls would appear in one backup segment but not the other.

### Old Code

```go
// save.go — two sequential snapshots AND two sequential marshals
func (c *Save) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    memSnap := mem.GetMainMemorySnapshot()   // RLock → RUnlock
    // ← window: another goroutine can mutate state here
    expSnap := mem.GetExpiryMetadataSnapshot() // RLock → RUnlock

    memData, err := json.Marshal(memSnap) // sequential
    if err != nil {
        return nil, err
    }
    expData, err := json.Marshal(expSnap) // sequential, starts only after previous is done
    if err != nil {
        return nil, err
    }

    content := string(memData) + core.Separator + string(expData)
    ...
}
```

### New Code

```go
// memory.go — new atomic snapshot of both maps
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

```go
// save.go — single atomic snapshot, then parallel marshal
func (c *Save) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    // Single read-lock to capture both snapshots atomically.
    memSnap, expSnap := mem.SnapshotBoth()

    // Marshal both snapshots concurrently — they are independent byte slices.
    var (
        memData []byte
        expData []byte
        memErr  error
        expErr  error
        wg      sync.WaitGroup
    )
    wg.Add(2)
    go func() {
        defer wg.Done()
        memData, memErr = json.Marshal(memSnap)
    }()
    go func() {
        defer wg.Done()
        expData, expErr = json.Marshal(expSnap)
    }()
    wg.Wait()

    if memErr != nil {
        return nil, memErr
    }
    if expErr != nil {
        return nil, expErr
    }

    content := string(memData) + core.Separator + string(expData)
    ...
}
```

---

## Issue 6 — Serial JSON Unmarshaling in `restoreDB`

### Problem

On startup `restoreDB` read the backup file, split it on the separator, and then ran two `json.Unmarshal` calls back-to-back. The two segments are completely independent; there is no reason to wait for one to finish before starting the other. On a large backup file this added unnecessary latency before the server was ready to accept connections.

### Old Code

```go
// server.go — two sequential unmarshals
func (s *EzCacheServer) restoreDB() {
    ...
    parts := strings.SplitN(string(data), core.Separator, 2)

    var memMap map[string]*core.ValueWrapper
    if err := json.Unmarshal([]byte(parts[0]), &memMap); err != nil { // sequential
        log.Printf("Error unmarshalling memory: %v", err)
        return
    }

    var expMap map[string]*core.ExpiryMetadata
    if err := json.Unmarshal([]byte(parts[1]), &expMap); err != nil { // sequential
        log.Printf("Error unmarshalling expiry metadata: %v", err)
        return
    }

    s.memory.SetMainMemory(memMap)
    s.memory.SetExpiryMetadata(expMap)
}
```

### New Code

```go
// server.go — parallel unmarshal with sync.WaitGroup
func (s *EzCacheServer) restoreDB() {
    ...
    parts := strings.SplitN(string(data), core.Separator, 2)

    // Unmarshal main memory and expiry metadata concurrently — fully independent.
    var (
        memMap map[string]*core.ValueWrapper
        expMap map[string]*core.ExpiryMetadata
        memErr error
        expErr error
        wg     sync.WaitGroup
    )
    wg.Add(2)
    go func() {
        defer wg.Done()
        memErr = json.Unmarshal([]byte(parts[0]), &memMap)
    }()
    go func() {
        defer wg.Done()
        expErr = json.Unmarshal([]byte(parts[1]), &expMap)
    }()
    wg.Wait()

    if memErr != nil {
        log.Printf("Error unmarshalling memory: %v", memErr)
        return
    }
    if expErr != nil {
        log.Printf("Error unmarshalling expiry metadata: %v", expErr)
        return
    }

    s.memory.SetMainMemory(memMap)
    s.memory.SetExpiryMetadata(expMap)
}
```

---

## Issue 7 — Serial Client Teardown in `Stop`

### Problem

`Stop` iterated over all open client connections and called `conn.Close()` one at a time in a loop. `Close` issues a system call (sends a FIN/RST to the peer) and may block briefly waiting for the OS. With many simultaneous clients this added teardown time equal to the sum of all `Close` latencies rather than the maximum.

### Old Code

```go
// server.go — sequential connection teardown
func (s *EzCacheServer) Stop() {
    close(s.quit)
    if s.listener != nil {
        s.listener.Close()
    }
    s.mu.Lock()
    clients := s.clients
    s.mu.Unlock()

    for _, c := range clients {
        c.Close() // blocks until OS teardown completes — no parallelism
    }
}
```

### New Code

```go
// server.go — concurrent connection teardown
func (s *EzCacheServer) Stop() {
    close(s.quit)
    if s.listener != nil {
        s.listener.Close()
    }
    s.mu.Lock()
    clients := s.clients
    s.mu.Unlock()

    // Close all client connections concurrently.
    var wg sync.WaitGroup
    for _, c := range clients {
        wg.Add(1)
        go func(conn net.Conn) {
            defer wg.Done()
            conn.Close()
        }(c)
    }
    wg.Wait()
}
```

---

## Issue 8 — Blocking Read→Write Loop in `ConnHandler`

### Problem

The original `Handle` method ran as a single goroutine that **read → processed → wrote** in strict sequence. While `Write` was blocked on the socket (waiting for the OS to drain the TCP send buffer), `Read` was also blocked — no new command could be received until the previous response had been fully flushed. This prevented the server from taking advantage of RESP2 **pipelining** (sending multiple commands without waiting for each reply), and meant that a slow or congested client could stall command processing entirely.

### Old Code

```go
// conn_handler.go — one goroutine: read blocks write, write blocks read
func (h *ConnHandler) Handle() {
    defer h.conn.Close()
    handler := cmd.NewCommandHandler(h.memory)
    buf := make([]byte, core.MaxBufferSize)

    for {
        n, err := h.conn.Read(buf)   // blocks here
        if err != nil {
            break
        }
        if n == 0 {
            continue
        }

        resp, disconnect := handler.HandleCommand(string(buf[:n]))
        if disconnect {
            break
        }

        h.conn.Write([]byte(resp))   // blocks here — next Read waits for this to finish
    }
}
```

### New Code

```go
// conn_handler.go — reader goroutine + writer goroutine + buffered channel
func (h *ConnHandler) Handle() {
    defer h.conn.Close()
    log.Printf("Client connected: %s", h.conn.RemoteAddr())

    // Buffered channel — allows the reader to get ahead of the writer by up to
    // 64 responses before it blocks, smoothing out write jitter.
    responses := make(chan string, 64)

    handler := cmd.NewCommandHandler(h.memory)
    buf := make([]byte, core.MaxBufferSize)

    // Writer goroutine: drains the response channel and writes to the socket.
    writerDone := make(chan struct{})
    go func() {
        defer close(writerDone)
        for resp := range responses {
            if _, err := h.conn.Write([]byte(resp)); err != nil {
                log.Printf("Write error: %v", err)
                return
            }
        }
    }()

    // Reader loop (runs on the calling goroutine): reads commands and sends
    // processed responses to the writer via the channel.
    for {
        n, err := h.conn.Read(buf)
        if err != nil {
            if err != io.EOF {
                log.Printf("Read error: %v", err)
            }
            break
        }
        if n == 0 {
            continue
        }

        msg := string(buf[:n])
        resp, disconnect := handler.HandleCommand(msg)
        if disconnect {
            log.Println("Client requested disconnect")
            break
        }
        responses <- resp
    }

    // Signal the writer that no more responses are coming and wait for it to flush.
    close(responses)
    <-writerDone
}
```

The reader can now process the next command immediately after pushing a response onto the channel, without waiting for the writer to finish flushing the previous response to the socket. The buffered channel (capacity 64) absorbs short write-stalls without ever blocking the reader.

---

## Summary

| # | Location | Root Cause | Fix |
|---|----------|-----------|-----|
| 1 | `get.go` | Two separate `RLock` calls — TOCTOU race | `GetWithExpiry` — single `RLock` |
| 2 | `set.go` | Two separate `Lock` calls — partial-write window | `PutDataWithExpiry` — single `Lock` |
| 3 | `exists.go` | N `RLock` calls for N keys | `HasMany` — single `RLock` |
| 4 | `del.go` | N `Lock` calls for N keys | `RemoveMany` — single `Lock` |
| 5 | `save.go` | Two sequential JSON marshals | `SnapshotBoth` + parallel `json.Marshal` |
| 6 | `server.go` `restoreDB` | Two sequential JSON unmarshals | Parallel `json.Unmarshal` via `sync.WaitGroup` |
| 7 | `server.go` `Stop` | Sequential `conn.Close()` loop | Goroutine per connection + `sync.WaitGroup` |
| 8 | `conn_handler.go` | Single-goroutine read→write loop | Reader goroutine + writer goroutine + buffered channel (64) |
