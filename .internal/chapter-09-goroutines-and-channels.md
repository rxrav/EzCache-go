# Chapter 9 — Goroutines, Channels, and the Reader/Writer Pipeline

## Chapter Goal

This chapter dissects `ConnHandler` — the most concurrently rich file in the codebase. You will understand goroutine lifecycle, buffered channels, the fan-out and fan-in patterns, and how to shut down a pipeline cleanly.

---

## 9.1 The Problem with a Single Goroutine

The naive implementation of a connection handler is a single-goroutine loop:

```go
// One goroutine: read → process → write → repeat
for {
    n, err := conn.Read(buf)     // blocks here
    if err != nil { break }
    
    resp, _ := handler.HandleCommand(string(buf[:n]))
    conn.Write([]byte(resp))     // blocks here
                                 // next Read doesn't start until Write completes
}
```

The problem: `conn.Write` is a system call that blocks until the kernel TCP stack accepts the data into its send buffer. While blocked in `Write`, we cannot process the next command — even if the client has already sent it.

For Redis's pipelining feature (sending multiple commands without waiting for each reply), this is a bottleneck. The client is waiting for responses, but our server is blocked flushing the previous one.

---

## 9.2 The Reader/Writer Pipeline

```go
// server/conn_handler.go
func (h *ConnHandler) Handle() {
    defer h.conn.Close()

    responses := make(chan string, 64)   // buffered channel

    handler := cmd.NewCommandHandler(h.memory)
    buf := make([]byte, core.MaxBufferSize)

    // ── Writer goroutine ──────────────────────────────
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

    // ── Reader loop ───────────────────────────────────
    for {
        n, err := h.conn.Read(buf)
        if err != nil {
            if err != io.EOF {
                log.Printf("Read error: %v", err)
            }
            break
        }
        if n == 0 { continue }

        resp, disconnect := handler.HandleCommand(string(buf[:n]))
        if disconnect { break }
        responses <- resp
    }

    close(responses)     // signal the writer: no more responses
    <-writerDone         // wait for the writer to finish flushing
}
```

Two goroutines now run concurrently for each connection:

```
                 ┌─────────────────────────────────┐
Client socket ──►│  Reader goroutine               │
                 │  Read → ProcessCommand → Send   │──► responses chan ──► Writer goroutine ──► Write to socket
                 └─────────────────────────────────┘
```

The reader can immediately process the next command after sending a response to the channel, regardless of whether the writer has sent the previous one. The buffered channel absorbs the difference in speed.

---

## 9.3 Buffered vs Unbuffered Channels

```go
// Unbuffered: send blocks until a receiver is ready
ch := make(chan string)

// Buffered with capacity 64: send only blocks when the channel is full
responses := make(chan string, 64)
```

With a 64-element buffer:
- If the reader produces responses faster than the writer can send them, up to 64 responses queue up before the reader blocks.
- If the writer is fast, the channel stays mostly empty and the reader never blocks.
- The buffer absorbs bursty writes without causing head-of-line blocking on the reader.

A capacity of 64 was chosen as a reasonable upper bound for typical pipelining batch sizes.

---

## 9.4 `for range` on a Channel

```go
for resp := range responses {
    h.conn.Write([]byte(resp))
}
```

This loop receives values from `responses` until the channel is **closed and drained** — i.e. all items that were sent before `close` are processed, and then the loop exits cleanly. It is the idiomatic way to consume a channel in a goroutine.

Compare to manual operation:
```go
// Equivalent but more verbose
for {
    resp, ok := <-responses
    if !ok {
        break   // channel closed and empty
    }
    h.conn.Write([]byte(resp))
}
```

---

## 9.5 `io.EOF` — Recognising a Clean Disconnect

```go
n, err := h.conn.Read(buf)
if err != nil {
    if err != io.EOF {
        log.Printf("Read error: %v", err)
    }
    break
}
```

`io.EOF` is the **sentinel error** signalling end-of-stream — the remote side closed the connection normally (sent a TCP FIN). It is not an error in the usual sense; it is expected when a client disconnects.

We must distinguish:
- `io.EOF` → client disconnected cleanly → no log, just exit the loop
- Other errors → network reset, timeout, etc. → log it

Logging `io.EOF` would fill the log with noise every time `redis-cli` exits.

---

## 9.6 Clean Pipeline Shutdown

When the reader exits its loop (on error, EOF, or EXIT command), it must coordinate with the writer:

```go
close(responses)  // 1. signal: no more responses coming
<-writerDone      // 2. wait: writer finishes flushing and closes writerDone
```

Step 1: `close(responses)` causes the writer's `for range responses` loop to exit after draining all remaining queued responses. It does not abort mid-write.

Step 2: `<-writerDone` receives from the `writerDone` channel. But `writerDone` is never explicitly sent to — the writer closes it when its goroutine exits:

```go
go func() {
    defer close(writerDone)   // ← closed on goroutine exit
    for resp := range responses { ... }
}()
```

After `close(writerDone)`, every `<-writerDone` returns the zero value immediately (no blocking). The reader goroutine unblocks, and `Handle()` returns, which triggers `defer conn.Close()`.

### Why not just `conn.Close()` immediately?

If we close the connection before the writer flushes, responses in the channel buffer are silently discarded. The client would receive incomplete output. The `<-writerDone` synchronisation ensures every response reaches the client before the connection closes.

---

## 9.7 Goroutine Closure and the Loop Variable Trap

This classic Go bug appears in the server:

```go
// WRONG — all goroutines capture the same 'c' variable
for _, c := range clients {
    go func() { c.Close() }()
}

// CORRECT — each goroutine gets its own copy of the value
for _, c := range clients {
    go func(conn net.Conn) { conn.Close() }(c)
}
```

In the wrong version, `c` is a loop variable that changes on each iteration. By the time the goroutines run, the loop may have finished and `c` points to the last value in the slice. All goroutines close the same connection.

In the correct version, `c` is passed as an argument. Arguments are evaluated at the call site — the current value of `c` is copied into `conn`, which belongs exclusively to that goroutine invocation.

**Rule**: never use loop variables inside goroutines without passing them as parameters or explicitly capturing them in a new local variable (`conn := c` inside the loop body also works).

---

## 9.8 `sync.Once` — Guaranteed Single Execution

```go
// server/integration_test.go
var (
    testServer *server.EzCacheServer
    startOnce  sync.Once
)

func getServer(t *testing.T) {
    startOnce.Do(func() {
        testServer = server.NewEzCacheServer()
        go func() { testServer.Start() }()
        time.Sleep(200 * time.Millisecond)
    })
}
```

`sync.Once.Do(f)` calls `f` exactly once, no matter how many goroutines call `Do` simultaneously. Subsequent calls return immediately without executing `f`.

This is used to start the shared test server exactly once for all 35 integration tests. Without `sync.Once`, each test calling `getServer` could attempt to start the server — causing `net.Listen` to fail with "address already in use" for all but the first.

`sync.Once` is the right tool when:
1. Initialisation must happen exactly once.
2. Multiple goroutines may trigger the initialisation concurrently.
3. The initialisation is safe to do lazily (not required at program start).

---

## 9.9 Goroutine Lifecycle Summary

Every goroutine in the server has a clear lifecycle:

| Goroutine | Created by | Exits when |
|-----------|-----------|-----------|
| Server `Start` accept loop | `main.go` via `s.Start()` | `s.Stop()` closes the listener |
| Per-connection `Handle` | Accept loop | Client disconnects or EXIT command |
| Writer goroutine | `Handle` | `responses` channel is closed |
| Teardown goroutines | `Stop` | `conn.Close()` completes |
| Test server | Integration test setup | Test process ends |

A goroutine with no exit condition is a **goroutine leak** — it runs forever, holding onto memory and potentially file handles. Every goroutine in this codebase has an explicit exit condition. Always ask: "When does this goroutine stop?"

---

## 9.10 Thinking About Concurrency

Use this mental checklist for any concurrent code you write:

1. **Shared state**: What data is accessed by more than one goroutine? Is it protected?
2. **Lock granularity**: Are locks held for the minimum necessary time?
3. **Atomicity**: Are operations that must appear atomic wrapped in a single lock acquisition?
4. **Goroutine exit**: Under what conditions does each goroutine exit? Is there a path that never exits?
5. **Channel closing**: Who closes the channel? (Rule: only the sender closes, never the receiver.)
6. **Race detector**: Will `go test -race` pass?

---

## Exercises

1. Remove the `<-writerDone` line from `Handle`. Write a test that detects the missing flush: send 10 pipelined commands, call `Stop` immediately after, and check whether all responses arrived.

2. Change `responses := make(chan string, 64)` to `responses := make(chan string)` (unbuffered). Describe what changes in behaviour under a pipelining workload. Does the correctness change?

3. Instrument `Handle` to log how many times the reader goroutine blocks on `responses <- resp`. Run a test that pipelines 100 commands and observe the log.

4. The writer goroutine currently exits early if `Write` returns an error. After it exits, the reader may try to send `responses <- resp` — and block forever because nobody is reading from the channel. Design a fix using a `done` channel and a `select` statement.
