# Building Redis in Go — A Curriculum for Junior Engineers

This guide uses the EzCache-Go codebase as the teaching vehicle. Every topic below maps to real files and real decisions you can read, run, and break. The goal is not just to understand *how* EzCache works, but to build the mental model of *why* each choice was made — so you can reason about similar problems independently.

---

## Module 0 — Before You Write a Line of Go

**Goal**: Understand what you are building before touching the keyboard.

### 0.1 What is Redis, really?
Redis is a **TCP server** that speaks a text-based wire protocol. Clients connect, send commands as formatted text, and receive formatted text back. Everything else — data structures, expiry, persistence — is implementation detail happening inside that process.

Key insight: Redis is not magic. It is a well-engineered dictionary with a network interface.

### 0.2 Read the RESP2 Specification
Before reading any Go code, read the RESP2 (Redis Serialization Protocol 2) spec:
- `+OK\r\n` — Simple string
- `-ERR message\r\n` — Error
- `:42\r\n` — Integer
- `$6\r\nfoobar\r\n` — Bulk string (length-prefixed)
- `*3\r\n$3\r\nSET\r\n$3\r\nkey\r\n$5\r\nvalue\r\n` — Array (commands arrive as arrays)

**Exercise**: Open a terminal and run `nc localhost 6379` against a real Redis instance. Type commands by hand. You are now a Redis client. Understand every character you send and receive before moving on.

### 0.3 Sketch the Architecture on Paper
Draw the flow before reading code:
```
Client TCP connection
        ↓
    Deserialize RESP2 bytes → string[]
        ↓
    Dispatch to command handler
        ↓
    Execute against in-memory store
        ↓
    Serialize result → RESP2 bytes
        ↓
    Write to TCP socket
```
The entire codebase is this diagram. Each Go package maps to one box.

---

## Module 1 — Go Fundamentals You Will Actually Use

**Goal**: Cover only the language features this project uses. No generics tour, no reflection deep-dive.

### 1.1 Interfaces
```go
// core/cmd/command.go
type Command interface {
    Build(args []interface{}) Command
    Validate() error
    Execute(mem *core.Memory) (*core.ValueWrapper, error)
}
```
An interface is a **contract**. Any type that implements these three methods *is* a `Command`. There is no `implements` keyword. This is how `CommandHandler` can invoke `PING`, `SET`, and `LRANGE` through the same code path without knowing which concrete type it holds.

**Exercise**: Add a new no-op command `NOOP`. Make it satisfy the interface. Register it in `CommandHandler`. Verify `NOOP` returns `+OK\r\n` without touching any other file.

### 1.2 Structs and Embedding
```go
type Set struct {
    Base       BaseCommand   // ← embedded struct
    optNxXx    string
    optExPx    string
    optTimeVal int64
}
```
`Base` carries the parsed command name and arguments. Every command struct embeds it. This is Go's answer to inheritance — composition, not subclassing.

### 1.3 Error Handling
Go has no exceptions. Errors are values returned as the last return value. This project defines a family of custom errors in `core/errors.go`:
- `ValidationError` — malformed client input
- `WrongTypeError` — operation on wrong data type (e.g. INCR on a list)
- `UnknownCommandError` — unrecognised command
- `EzCacheError` — general server error

**Lesson**: Error types let callers make decisions. `CommandHandler` checks `errors.As(err, &ValidationError{})` to decide whether to send `-ERR` vs. `-WRONGTYPE`. If all errors were plain strings this distinction would be lost.

### 1.4 Goroutines and Channels — the 60-Second Version
```go
go func() { /* runs concurrently */ }()  // spawn

ch := make(chan string, 64)  // buffered channel
ch <- "hello"                // send (non-blocking up to capacity)
msg := <-ch                  // receive
close(ch)                    // signal: no more sends
for msg := range ch { }      // drain until closed
```
Goroutines are cheap (~2 KB stack). A production Go server can have tens of thousands. Channels are the idiomatic way goroutines hand data to each other.

### 1.5 `sync.RWMutex`
```go
var mu sync.RWMutex

mu.RLock()   // multiple readers can hold this simultaneously
mu.RUnlock()

mu.Lock()    // exclusive: blocks until all readers and writers are gone
mu.Unlock()
```
A cache server is read-heavy. `RWMutex` is the right tool because concurrent reads do not block each other — only writes require exclusivity.

---

## Module 2 — The Data Model

**Goal**: Understand what lives in memory and why it is structured this way.

### 2.1 `ValueWrapper` — One Type to Hold Everything
```
core/value_wrapper.go
core/value_type.go
```
Redis stores strings, integers, and lists under the same key namespace. In Go we need one type that can hold any of these. `ValueWrapper` wraps an `interface{}` value alongside a `ValueType` discriminator:
```go
type ValueWrapper struct {
    Value     interface{}
    ValueType ValueType
}
```
**Lesson**: `interface{}` (or `any`) sacrifices compile-time type safety for runtime flexibility. The `ValueType` field is the explicit tag that lets code safely assert `vw.Value.(string)` or `vw.Value.(int)` without panicking.

**Exercise**: What happens if you remove the type check in `Get.Execute` and just call `vw.Value.(string)` unconditionally? Write a test that exposes the panic. Then fix it the right way.

### 2.2 Expiry as Separate Metadata
```
core/expiry_metadata.go
core/memory.go
```
Expiry is stored in a **separate map** (`expiryMetadata`) rather than inside `ValueWrapper`. This is a deliberate data modelling choice:
- Keys without TTL have no entry in `expiryMetadata` at all — no `nil` pointer to check, no extra memory per key
- The two maps can be snapshotted and marshalled independently

Draw the two maps side by side. Notice that `expiryMetadata[key]` is absent (not `nil`) for keys with no expiry set.

### 2.3 `Memory` — The Thread-Safe Store
```
core/memory.go
```
`Memory` is the single source of truth. Everything goes through its methods. No command ever touches the raw maps directly. This is the **repository pattern** applied to an in-memory structure.

Walk through every method:
| Method | Lock | Purpose |
|--------|------|---------|
| `PutData` | Write | Store a value |
| `PutExpiryData` | Write | Store expiry metadata |
| `Get` | Read | Fetch a value |
| `GetExpMd` | Read | Fetch expiry metadata |
| `Has` | Read | Key existence check |
| `Remove` | Write | Delete key and metadata |
| `FullFlush` | Write | FLUSHALL |
| `GetWithExpiry` | Read | Atomic fetch of value + expiry |
| `PutDataWithExpiry` | Write | Atomic store of value + expiry |
| `HasMany` | Read | Bulk existence check |
| `RemoveMany` | Write | Bulk delete |
| `SnapshotBoth` | Read | Atomic snapshot of both maps |

**Question for students**: Why do `GetMainMemorySnapshot` and `GetExpiryMetadataSnapshot` still exist alongside `SnapshotBoth`? What would you do with them if you were refactoring?

---

## Module 3 — The Wire Protocol

**Goal**: Read and write RESP2 without a library.

### 3.1 Serialization
```
core/serializer.go
```
A serializer takes a Go value and produces a byte sequence the client understands. There is no magic — it is string formatting:
```go
func (s *Resp2Serializer) SerializeString(str string) string {
    return "+" + str + "\r\n"
}
func (s *Resp2Serializer) SerializeInt(n int) string {
    return ":" + strconv.Itoa(n) + "\r\n"
}
```
**Exercise**: Open `core/serializer_test.go`. All 14 tests are pure table-driven input→output assertions. Before reading the implementation, write 3 new test cases for edge cases you can think of — empty string, negative integer, array of one element. Run them. See which ones catch bugs.

### 3.2 Deserialization
```
core/deserializer.go
```
Going the other direction: raw bytes arriving from the socket → parsed Go values. The incoming format from `redis-cli` or Jedis is always a RESP2 array: `*N\r\n` followed by N bulk strings.

Walk through `DeserializeArray` line by line. Notice how it reads the `*N` header, then loops N times reading `$len\r\ndata\r\n` pairs. This is a hand-rolled recursive descent parser for a deliberately simple grammar.

**Exercise**: What does `DeserializeArray` return for the input `*0\r\n`? What should it return? Write a test, then check the implementation.

### 3.3 Why No Third-Party Parser?
A deliberate choice was made to implement RESP2 from scratch instead of using a library. Discuss the trade-offs:
- **Pro**: Zero dependencies, the protocol is simple enough
- **Pro**: Educational value — you understand every byte
- **Con**: A production implementation should handle partial reads (TCP can deliver `*3\r\n$3\r\nSET` in one packet and `\r\n$3\r\nkey\r\n...` in the next)
- **Con**: Edge cases in the spec (inline commands, pipelining at the byte level) are not handled

**Lesson**: EzCache's deserializer assumes the full command arrives in a single `Read()` call. When does this assumption break? (Answer: under high throughput or with large values. A production Redis implementation uses a ring buffer and processes frames incrementally.)

---

## Module 4 — Command Dispatch

**Goal**: Understand the Strategy pattern and how commands are registered and invoked.

### 4.1 The Command Interface (Strategy Pattern)
Every command follows the same three-step lifecycle:
1. `Build(args)` — set fields from the raw argument list
2. `Validate()` — check argument count and types, return early with an error if invalid
3. `Execute(mem)` — perform the operation, return result

This is the **Strategy pattern**: the algorithm (command logic) is encapsulated in an object and selected at runtime. `CommandHandler` does not need a 15-way `if/else` — it queries a map and calls the same interface methods on whatever it finds.

### 4.2 `CommandHandler`
```
core/cmd/command_handler.go
```
The handler:
1. Deserializes the raw RESP2 bytes into a string array
2. Looks up the first element (command name) in a dispatch map
3. Calls `Build → Validate → Execute`
4. Serializes the result back to RESP2

**Exercise**: Read `CommandHandler.HandleCommand` and trace the exact path for the command `SET mykey 42 EX 60`. Name every function call, every type assertion, and every lock acquisition.

### 4.3 Walking the Command Implementations

Suggested reading order — each builds on the previous:

| File | What it teaches |
|------|----------------|
| `ping.go` | Simplest possible command — no args, fixed response |
| `echo.go` | One arg, direct return |
| `get.go` | Read with expiry check, nil handling |
| `set.go` | Write with options parsing (NX/XX/EX/PX) |
| `incr.go` / `decr.go` | Type-safe mutation — must verify `ValueTypeNumber` |
| `exists.go` / `del.go` | Variadic keys, return counts |
| `lpush.go` / `rpush.go` | List operations — `ValueTypeList`, `interface{}` as `[]interface{}` |
| `lrange.go` | Offset arithmetic, negative index semantics |
| `flushall.go` | Destructive operation — single method call |
| `save.go` | Persistence — JSON serialization + parallel I/O |

For each file, before reading the code, ask: *What should this method return if the key does not exist? If the key holds the wrong type? If the arguments are out of range?* Then verify your expectations against the implementation and the tests.

---

## Module 5 — The TCP Server

**Goal**: Understand how Go's `net` package is used to build a production-style server.

### 5.1 The Accept Loop
```
server/server.go — Start()
```
```go
ln, err := net.Listen("tcp", ":6379")
for {
    conn, err := ln.Accept()  // blocks until a client connects
    go func(c net.Conn) {
        NewConnHandler(c, memory).Handle()
    }(conn)                   // handle each connection in its own goroutine
}
```
This is the canonical Go server pattern. `net.Listen` binds the socket. `Accept` blocks until a client arrives. Each connection is handed to a goroutine immediately so `Accept` can loop back and take the next connection. The server is now limited only by available goroutines and memory, not by sequential processing.

**Question**: What sets the upper bound on how many concurrent connections this server can handle?

### 5.2 Graceful Shutdown
```
server/server.go — Stop()
```
The `quit chan struct{}` is the shutdown signal. When `Stop` calls `close(quit)`, the `Accept` loop's error check `case <-s.quit: return nil` fires and the server exits cleanly. This is the idiomatic Go pattern for broadcasting a cancellation signal to multiple goroutines without sending a value.

**Exercise**: What happens to in-flight requests when `Stop` is called? Are they completed before the process exits, or are they cut off? Trace the code and write down your answer. Then think about what you would need to add to guarantee in-flight requests complete.

### 5.3 Per-Connection Pipelining
```
server/conn_handler.go
```
This is the most sophisticated piece of the codebase. Read it carefully.

The naive approach runs read → process → write sequentially in one goroutine. The problem: `Write` blocks on the OS network stack. While waiting for the OS to drain the TCP send buffer, the goroutine cannot read the next command.

The solution: **split into two goroutines connected by a channel**.

```
Reader goroutine:                 Writer goroutine:
  Read bytes from socket            for resp := range responses
  Process command                     Write bytes to socket
  responses <- result
```

The buffered channel (`cap=64`) means the reader can be up to 64 commands ahead of the writer before it ever blocks. A pipelining client (sending many commands without waiting for replies) benefits directly from this.

**Shutdown sequence** — understand this carefully:
1. `Read` returns an error (client disconnected or `conn.Close` called by `Stop`)
2. Reader loop breaks
3. `close(responses)` — signals writer that no more data is coming
4. `<-writerDone` — reader blocks until writer has flushed everything and exited
5. `defer conn.Close()` runs

**Exercise**: What happens if the writer goroutine exits early (e.g. due to a write error) but the reader is still running? The `responses <- resp` send would block forever. How would you handle this? (Hint: `select` with a `done` channel.)

---

## Module 6 — Concurrency Correctness

**Goal**: Learn to reason about shared state, race conditions, and lock granularity.

### 6.1 Why Locks?
Multiple goroutines (one per client connection) all call `mem.Get`, `mem.Set`, etc. simultaneously. Without synchronisation, two goroutines modifying a map concurrently produce undefined behaviour in Go — the runtime detects this and panics with "concurrent map read and map write".

**Exercise**: Clone the repo. Remove the mutex from `Memory`. Write a test that spawns 100 goroutines each incrementing the same key 1000 times. Run with `-race`. Observe.

### 6.2 `RWMutex` vs `Mutex`
- Use `Mutex` (exclusive) when you write: nobody else can read or write while you hold it
- Use `RWMutex` (shared read) when reads vastly outnumber writes: multiple readers proceed in parallel

For a cache server under typical load, this matters. An `EXISTS` command should not block a concurrent `GET`.

### 6.3 Lock Granularity — The Class Discussion
Present these three designs and discuss the trade-offs:

**Design A — One global mutex** (simplest)
Every method locks the whole `Memory` struct. No races possible. But every read blocks every other read.

**Design B — Per-key mutex** (most granular)
A `sync.Map` or `map[string]*sync.Mutex`. Reads on different keys execute fully in parallel. But storing a mutex per key uses memory, and you need a second lock to protect the per-key map itself.

**Design C — Single `RWMutex` on the struct** (what EzCache uses)
Balance between simplicity and parallelism. All reads run in parallel with each other. Writes block everything. Correct for a cache where reads dominate.

### 6.4 TOCTOU — The Subtle Race
Show this code:
```go
// BAD — two separate lock acquisitions
obj := mem.Get(key)      // RLock, RUnlock
expMd := mem.GetExpMd(key) // RLock, RUnlock — window here
```
Ask: *What can another goroutine do between these two calls?* Answer: issue a `DEL key`. `obj` is non-nil but `expMd` and `mainMemory[key]` are gone. The GET returns stale data for a deleted key.

Then show the fix: `GetWithExpiry` holds the lock across both lookups. See `REPORT.md` Issue 1 for the full before/after.

### 6.5 The Go Race Detector
```bash
go test ./... -race
```
Always run with `-race` during development. The race detector instruments memory accesses at compile time and reports races at runtime. It has near-zero false positives. A passing `-race` test suite is a minimum bar, not a guarantee.

---

## Module 7 — Persistence

**Goal**: Understand the SAVE command and the snapshot-restore cycle.

### 7.1 JSON as a Persistence Format
EzCache uses `encoding/json` to serialise both maps to a file separated by `\n__SEP__\n`. This is simple and debuggable — you can `cat ezcache.backup` and read it. It is also slow for large datasets (full rewrite on every `SAVE`).

**Discussion**: Redis uses RDB (binary, compact, fast) and AOF (append-only log, crash-safe). What are the trade-offs between JSON snapshot, RDB, and AOF? What would you add to EzCache to make it crash-safe?

### 7.2 `ValueWrapper` Custom JSON Marshaling
```
core/value_wrapper.go — MarshalJSON / UnmarshalJSON
```
`interface{}` does not round-trip cleanly through `encoding/json` — a `float64` comes back where an `int` was stored. `ValueWrapper` implements custom `MarshalJSON`/`UnmarshalJSON` to preserve the original type using the `ValueType` discriminator field.

This is a common pattern when working with dynamically-typed data in Go. Study it.

### 7.3 Parallel Snapshot
```
core/cmd/save.go — Execute()
```
The two JSON marshals are independent. They run in parallel goroutines coordinated by `sync.WaitGroup`. The single call to `SnapshotBoth` ensures both snapshots are taken atomically (under one `RLock`), so the backup file is always internally consistent.

**Exercise**: Remove the `SnapshotBoth` atomic snapshot. Replace it with two separate snapshot calls. Write a test that triggers a `SET` between the two snapshots. Show that the saved file is now inconsistent (value present in memory snapshot but no corresponding expiry, or vice versa).

---

## Module 8 — Testing Strategy

**Goal**: Understand the four test files and write tests confidently.

### 8.1 Unit Tests — No Network, No State
```
core/serializer_test.go     — 14 tests
core/deserializer_test.go   — 13 tests
```
Pure functions: input in, output out. Table-driven. Zero setup. These run in milliseconds. Write them first when adding a new command — they catch protocol formatting bugs before any network code runs.

### 8.2 Command Tests — In-Process, Shared Memory
```
core/cmd/command_handler_test.go — 36 tests
```
Create a `Memory`, create a `CommandHandler`, call `HandleCommand` with raw RESP2 strings, assert RESP2 response strings. No TCP. No goroutines. This is the most valuable layer for command logic coverage.

**Pattern to follow**:
```go
func TestSetAndGet(t *testing.T) {
    mem := core.NewMemory()
    h := cmd.NewCommandHandler(mem)

    resp := h.HandleCommand("*3\r\n$3\r\nSET\r\n$3\r\nfoo\r\n$3\r\nbar\r\n")
    assert(t, resp, "+OK\r\n")

    resp = h.HandleCommand("*2\r\n$3\r\nGET\r\n$3\r\nfoo\r\n")
    assert(t, resp, "$3\r\nbar\r\n")
}
```

### 8.3 Integration Tests — Real TCP
```
server/integration_test.go — 35 tests
```
A real `EzCacheServer` starts on a random port via `sync.Once` (shared across all tests in the package to avoid port conflicts). Tests connect with `net.Dial`, send raw RESP2, and assert responses. This layer catches issues that only appear over a real socket — connection handling, shutdown behaviour, pipelining.

**Key technique — `sync.Once` for shared test server**:
```go
var (
    testServer *EzCacheServer
    once       sync.Once
    testPort   int
)

func setup() {
    once.Do(func() {
        testServer = NewEzCacheServer()
        // ... start in goroutine
    })
}
```
Calling `once.Do` from every test ensures the server starts exactly once, regardless of how many tests run or in what order.

### 8.4 What Is Not Tested (and Why It Matters)
- **Concurrency**: The tests are mostly sequential. Add a test that fires 50 goroutines each issuing `INCR` and verify the final count is exactly 50. Run with `-race`.
- **Partial TCP reads**: The deserializer assumes full commands arrive in one `Read`. No test verifies behaviour when a command is split across two packets.
- **Expiry under time pressure**: TTL tests that don't use `time.Sleep` but instead manipulate `ExpiryMetadata.SetAt` directly to simulate elapsed time.

---

## Module 9 — Capstone Project

Build the following features on top of EzCache using what you have learned. Each is a self-contained vertical slice requiring changes to `Memory`, a command implementation, a test file, and the command handler registration.

### Level 1 — Warm-Up
- **TTL command**: Return the remaining time-to-live in milliseconds for a key. Return `-1` if no expiry, `-2` if key does not exist.
- **APPEND command**: Append a string to an existing string value. Create the key if it does not exist.
- **GETDEL command**: Atomically get and delete a key in a single lock acquisition.

### Level 2 — Intermediate
- **MSET / MGET**: Set or get multiple key-value pairs in a single command. Implement as bulk atomic operations on `Memory` (single lock, N writes/reads).
- **EXPIRE command**: Set a TTL on an existing key that was created without one. Return `1` if the key exists, `0` if not.
- **TYPE command**: Return the type of the value stored at a key (`string`, `list`, `integer`, `none`).

### Level 3 — Advanced
- **HSET / HGET / HDEL**: Hash data type. Add `ValueTypeHash` and store `map[string]string` under a key. Handle `WRONGTYPE` errors when a non-hash key is accessed with hash commands.
- **Keyspace notifications**: After each write command, publish the affected key to a channel. Add a `SUBSCRIBE` command that lets clients receive these notifications in real time. This requires understanding Go channels across goroutines for a pub/sub pattern.
- **Incremental persistence**: Instead of a full JSON snapshot on `SAVE`, append each write command to an AOF (Append-Only File) log. On restart, replay the AOF to rebuild state rather than deserialising JSON. Compare crash-safety and startup time between the two approaches.

---

## Appendix — Recommended Reading Order for the Codebase

For a student sitting down with this repo for the first time:

```
1.  go.mod                           — understand the module name and Go version
2.  core/constants.go                — CRLF, type chars, buffer size, file name
3.  core/value_type.go               — the ValueType iota
4.  core/expiry_metadata.go          — the TTL structure
5.  core/value_wrapper.go            — how multiple types are stored + JSON round-trip
6.  core/errors.go                   — the error taxonomy
7.  core/memory.go                   — the store: focus on lock usage in every method
8.  core/serializer.go               — RESP2 output
9.  core/serializer_test.go          — read tests before the implementation
10. core/deserializer.go             — RESP2 input
11. core/deserializer_test.go
12. core/cmd/command.go              — the interface contract
13. core/cmd/ping.go                 — simplest implementation
14. core/cmd/get.go                  — expiry logic
15. core/cmd/set.go                  — options parsing
16. core/cmd/command_handler.go      — dispatch 
17. core/cmd/command_handler_test.go — the most instructive test file
18. server/server.go                 — TCP accept loop, shutdown, restore
19. server/conn_handler.go           — reader/writer goroutine pipeline
20. server/integration_test.go       — end-to-end tests
21. main.go                          — entry point (deliberately trivial)
22. REPORT.md                        — the concurrency issues and fixes
```

---

## Appendix — Common Mistakes Junior Engineers Make in This Type of Project

| Mistake | Why It Happens | Correct Approach |
|---------|---------------|-----------------|
| Using a global variable for `Memory` | Seems convenient | Thread-local or injected dependency; global state makes tests interfere with each other |
| Forgetting `defer mu.Unlock()` | Early return before `Unlock` | Always `defer` the unlock immediately after locking |
| Locking inside a function that is *called* while already holding the lock | Locks are not reentrant in Go | Design lock boundaries at the method level; document which methods require the caller to hold a lock |
| Using `sync.Map` everywhere | "It's thread-safe!" | `sync.Map` has poor performance for read-heavy workloads with known key types; `map + RWMutex` is almost always faster |
| Spawning goroutines that can never exit | Forgetting to signal shutdown | Every goroutine needs a clear exit condition; document it |
| Not running `go test -race` | Tests pass without it | `-race` is mandatory; add it to your CI pipeline |
| Parsing commands in the business logic | Mixing concerns | Deserialise at the edge (handler), pass clean types inward |
| Returning `nil, nil` ambiguity | Key not found vs. value is nil | Use a sentinel, a boolean second return, or a typed "not found" response |
