# Chapter 10 — Persistence and Integration Testing

## Chapter Goal

The final chapter closes the loop: we save state to disk and restore it on restart, and we verify the whole system end-to-end with real TCP connections. This chapter covers `encoding/json`, custom marshaling, parallel I/O, `sync.Once`, and the difference between unit, integration, and system tests.

---

## 10.1 The SAVE Command

`SAVE` writes a point-in-time snapshot of the entire database to `./ezcache.backup`. The file contains two JSON objects separated by a fixed delimiter.

```go
// core/cmd/save.go
func (c *Save) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    // Step 1: atomic snapshot of both maps
    memSnap, expSnap := mem.SnapshotBoth()

    // Step 2: marshal both concurrently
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

    if memErr != nil { return nil, memErr }
    if expErr != nil { return nil, expErr }

    content := string(memData) + core.Separator + string(expData)
    if err := os.WriteFile(core.DatFileNameAtCurrPath, []byte(content), 0644); err != nil {
        return nil, err
    }
    return &core.ValueWrapper{Value: "OK", ValueType: core.ValueTypeString}, nil
}
```

### Why snapshot first?

`json.Marshal` is a CPU-bound operation that can take milliseconds on a large data set. If we held the `Memory` lock during marshaling, no client could read or write for that entire duration. `SnapshotBoth` takes one fast copy under a read-lock, releases the lock, and hands the copy to the marshaler.

### Two goroutines for two independent marshals

The memory map and the expiry map are completely independent data structures. Neither marshal needs any result from the other. Running them in parallel — coordinated by `sync.WaitGroup` — cuts the total marshal time roughly in half.

### `os.WriteFile(path, data, perm)`

Writes `data` to the file atomically from the OS perspective (creates or truncates), with permission bits `0644` (`-rw-r--r--`). For crash safety, a production implementation would write to a temp file and rename — but `os.WriteFile` is correct for a learning project.

---

## 10.2 The Backup File Format

```
{"key1":{"value":"hello","valueType":"STRING"},...}
\n__SEP__\n
{"key1":{"setAt":1700000000000,"validFor":60000},...}
```

Two JSON objects, separated by `\n__SEP__\n`. The separator must not appear in valid JSON (JSON strings can theoretically contain it, but it is sufficiently unlikely for a cache server). On restore, `strings.SplitN(data, core.Separator, 2)` splits cleanly into exactly two parts.

---

## 10.3 Custom JSON Marshaling (Revisited in Context)

`json.Marshal(memSnap)` calls `MarshalJSON()` on each `*ValueWrapper` in the map. Without the custom marshaler, an `int` stored in `interface{}` would survive as a `float64` after a round-trip through JSON. With the custom marshaler, each `ValueWrapper` is written with an explicit `"valueType"` field that drives correct decoding on restore.

Inspect the backup file after running `SAVE`:

```bash
cat ezcache.backup
```

You should see valid JSON. Try `python -m json.tool` on each half of the file (split on `__SEP__`) to pretty-print and verify it.

---

## 10.4 Restore on Startup

```go
// server/server.go — restoreDB
func (s *EzCacheServer) restoreDB() {
    data, err := os.ReadFile(core.DatFileNameAtCurrPath)
    if err != nil {
        if os.IsNotExist(err) {
            log.Println("Backup file not found, nothing to restore")
            return
        }
        ...
    }

    parts := strings.SplitN(string(data), core.Separator, 2)
    if len(parts) != 2 {
        log.Println("Backup file malformed, skipping restore")
        return
    }

    var wg sync.WaitGroup
    wg.Add(2)
    go func() {
        defer wg.Done()
        json.Unmarshal([]byte(parts[0]), &memMap)
    }()
    go func() {
        defer wg.Done()
        json.Unmarshal([]byte(parts[1]), &expMap)
    }()
    wg.Wait()

    s.memory.SetMainMemory(memMap)
    s.memory.SetExpiryMetadata(expMap)
}
```

The same parallel pattern: two goroutines unmarshal independently, `WaitGroup` synchronises, then results are applied to `Memory` under its write lock (inside `SetMainMemory` and `SetExpiryMetadata`).

### `os.IsNotExist`

```go
os.IsNotExist(err)
// equivalent in modern Go:
errors.Is(err, os.ErrNotExist)
```

Both check whether an OS error means "file not found". Always use one of these — do not compare `err.Error()` strings, which vary across OS and Go versions.

---

## 10.5 Three Testing Levels

The test suite has three distinct layers, each with a different scope and cost:

| Layer | Files | Scope | Server? | Network? |
|-------|-------|-------|---------|---------|
| Unit | `core/serializer_test.go`, `core/deserializer_test.go` | Single function | No | No |
| Command | `core/cmd/command_handler_test.go` | Full command path | No | No |
| Integration | `server/integration_test.go` | Full system | Yes | Yes |

Write unit tests first. They run fastest (milliseconds) and are the easiest to debug. Write integration tests last — they are the most realistic but also the slowest and most fragile.

---

## 10.6 Integration Test Architecture

```go
// server/integration_test.go — package declaration
package server_test   // ← external test package
```

Note `server_test`, not `server`. This is an **external test package** — it can only access exported identifiers from `server`. This is intentional: the integration tests test the public API, not internal implementation details.

### Shared server with `sync.Once`

```go
var (
    testServer *server.EzCacheServer
    startOnce  sync.Once
)

func getServer(t *testing.T) {
    t.Helper()
    startOnce.Do(func() {
        testServer = server.NewEzCacheServer()
        go func() {
            if err := testServer.Start(); err != nil { }
        }()
        time.Sleep(200 * time.Millisecond)
    })
}
```

All 35 integration tests call `getServer`. `sync.Once` guarantees the server starts exactly once. The `time.Sleep(200ms)` gives the server time to bind the port before the first test tries to connect.

A cleaner approach would be to retry the connection in `newClient` rather than sleep — but the sleep is simple and works reliably.

### `t.Helper()`

```go
func newClient(t *testing.T, name string) *client.TestClient {
    t.Helper()
    ...
}
```

`t.Helper()` marks the current function as a test helper. When the helper calls `t.Fatal`, the failure line number reported points to the *call site* in the test function, not the line inside `newClient`. This is the correct way to write test helper functions.

---

## 10.7 The Test Client

```go
// client/client.go
func (c *TestClient) TryConnect() error {
    addr := net.JoinHostPort(c.Host, fmt.Sprintf("%d", c.Port))
    for i := 1; i <= 3; i++ {
        conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
        if err == nil {
            c.conn = conn
            return nil
        }
        if i == 3 {
            return fmt.Errorf("max connection attempts exceeded: %w", err)
        }
        time.Sleep(500 * time.Millisecond)
    }
    return nil
}
```

### `net.JoinHostPort`

```go
net.JoinHostPort("127.0.0.1", "6379")   // "127.0.0.1:6379"
net.JoinHostPort("::1", "6379")          // "[::1]:6379"   ← IPv6 needs brackets
```

`JoinHostPort` handles IPv6 correctly. The naive `host + ":" + port` breaks for IPv6 addresses — the port would be ambiguous without brackets. Always use `JoinHostPort`.

### `net.DialTimeout`

```go
conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
```

Like `net.Dial` but with a timeout. If the connection does not succeed within 2 seconds, it returns an error. Essential for tests — a hanging connect would stall the entire test suite.

### Retry logic

Up to 3 connection attempts with 500ms between them. This makes the client resilient to the server being slightly slow to start — relevant in integration tests where the server starts in a goroutine and there is a brief window before it is ready.

---

## 10.8 Writing an Integration Test

```go
func TestSetAndGet(t *testing.T) {
    getServer(t)
    c := newClient(t, "test-client")
    defer c.Close()

    resp, err := c.Send(buildCmd("SET", "name", "alice"))
    if err != nil {
        t.Fatal(err)
    }
    if resp != "+OK\r\n" {
        t.Errorf("SET: got %q, want %q", resp, "+OK\r\n")
    }

    resp, err = c.Send(buildCmd("GET", "name"))
    if err != nil {
        t.Fatal(err)
    }
    if resp != "$5\r\nalice\r\n" {
        t.Errorf("GET: got %q, want %q", resp, "$5\r\nalice\r\n")
    }
}
```

`buildCmd` constructs a RESP2 array string:

```go
func buildCmd(parts ...string) string {
    var sb strings.Builder
    sb.WriteString(fmt.Sprintf("*%d\r\n", len(parts)))
    for _, p := range parts {
        sb.WriteString(fmt.Sprintf("$%d\r\n%s\r\n", len(p), p))
    }
    return sb.String()
}
```

The variadic `...string` parameter accepts any number of string arguments — convenient for building commands with varying argument counts.

---

## 10.9 Running the Full Test Suite

```bash
# All tests, verbose
go test ./... -v

# With race detector (always do this)
go test ./... -race

# Integration tests only with a longer timeout (they start a real server)
go test ./server/... -v -timeout 30s

# A specific test by name
go test ./server/... -v -run TestSetAndGet
```

All 98 tests should pass. The integration tests will take slightly longer due to the `time.Sleep(200ms)` server startup time.

---

## 10.10 What a Production System Would Add

EzCache is a complete, correct, and well-tested learning implementation. Here is what separates it from production Redis:

| Gap | Description | Redis's solution |
|-----|-------------|-----------------|
| Incremental parsing | Full command must arrive in one `Read` | Ring buffer + incremental state machine |
| AOF (Append-Only File) | Every write is lost until next SAVE | Append each command to AOF log; fsync per write or per second |
| Replication | Single server, no replicas | Leader/follower replication over RESP2 |
| Keyspace notifications | No pub/sub | Client SUBSCRIBE channel; writers publish events |
| Cluster | Single node | Consistent hashing across nodes |
| Memory limits | No eviction policy | LRU/LFU eviction when `maxmemory` is reached |
| Read repair | Expired keys visible until accessed | Active expiry: background sweeper + lazy deletion |
| Metrics | No stats | `INFO` command; Prometheus integration |

Each gap is a potential follow-up project. Start with AOF (append `SAVE` after every write) — it teaches `os.OpenFile` with `O_APPEND`, fsync, and log replay, all in under 100 lines.

---

## Exercises

1. Run `go run main.go`, connect with `redis-cli`, set 5 keys, run `SAVE`, then restart the server. Use `GET` on all 5 keys. Verify they survive the restart.

2. Set a key with `SET foo bar EX 5` (5-second TTL). Run `SAVE`. Wait 6 seconds. Restart the server. Run `GET foo`. What do you get? Why? Is this the correct behaviour?

3. The parallel marshal in `Save.Execute` captures `memErr` and `expErr` in closures. These are regular (non-atomic) variables. Is it safe to read them after `wg.Wait()`? Why?

4. Write an integration test for the full SAVE→restart→verify cycle: set 3 keys, call SAVE, create a new `EzCacheServer`, start it, connect, verify all 3 keys are present. You will need to call `testServer.Stop()` and start a fresh server.
