# Chapter 8 — The TCP Server

## Chapter Goal

The server is the layer that connects the network to the command engine. This chapter covers Go's `net` package, the accept loop, graceful shutdown, and per-connection goroutine spawning — the patterns that underpin almost every Go network service.

---

## 8.1 The Server Struct

```go
// server/server.go
type EzCacheServer struct {
    memory   *core.Memory
    listener net.Listener
    mu       sync.Mutex
    clients  []net.Conn
    quit     chan struct{}
}
```

| Field | Type | Purpose |
|-------|------|---------|
| `memory` | `*core.Memory` | The shared in-memory store — passed to every connection handler |
| `listener` | `net.Listener` | The bound TCP socket — `Accept` is called on this |
| `mu` | `sync.Mutex` | Protects the `clients` slice from concurrent access |
| `clients` | `[]net.Conn` | All active connections — needed for graceful shutdown |
| `quit` | `chan struct{}` | Shutdown signal — closed by `Stop`, watched by the accept loop |

### Why `chan struct{}` for the quit channel?

`struct{}` is a zero-size type — it occupies zero bytes. `chan struct{}` carries no data; it is used purely as a signal. When `close(quit)` is called, every goroutine waiting on `<-quit` unblocks. This is Go's idiomatic broadcast cancellation mechanism.

Compare to `chan bool`: you would send `true` to signal shutdown, but that only unblocks one receiver. `close` unblocks all receivers simultaneously.

---

## 8.2 Constructor and Startup

```go
func NewEzCacheServer() *EzCacheServer {
    s := &EzCacheServer{
        memory: core.NewMemory(),
        quit:   make(chan struct{}),
    }
    s.restoreDB()   // load from backup file if it exists
    return s
}
```

`make(chan struct{})` creates an **unbuffered channel**. An unbuffered channel has capacity 0 — sends block until a receiver is ready. Since we only ever `close` this channel (never send on it), the unbuffered vs buffered distinction does not matter here.

The `restoreDB` call means every startup attempt to load from `./ezcache.backup`. If the file does not exist, it logs a message and continues with an empty store.

---

## 8.3 The Accept Loop

```go
func (s *EzCacheServer) Start() error {
    ln, err := net.Listen("tcp", fmt.Sprintf(":%d", Port))
    if err != nil {
        return err
    }
    s.listener = ln
    log.Printf("EzCache server v%s started on port %d", Version, Port)

    for {
        conn, err := ln.Accept()   // blocks until a client connects
        if err != nil {
            select {
            case <-s.quit:
                return nil   // clean shutdown
            default:
                log.Printf("Accept error: %v", err)
                continue
            }
        }
        s.mu.Lock()
        s.clients = append(s.clients, conn)
        s.mu.Unlock()

        go func(c net.Conn) {
            NewConnHandler(c, s.memory).Handle()
        }(conn)
    }
}
```

### `net.Listen`

`net.Listen("tcp", ":6379")` binds to all interfaces on port 6379 and returns a `net.Listener`. The bind fails immediately if the port is in use — `Start` returns the error to `main`, which calls `log.Fatalf`.

### `ln.Accept()`

`Accept` blocks the goroutine until a client connects. When a client connects, it returns a `net.Conn` — a full-duplex channel to that specific client. The `net.Conn` interface has `Read`, `Write`, and `Close` methods, matching what we use in `ConnHandler`.

### The `select` for shutdown detection

```go
if err != nil {
    select {
    case <-s.quit:
        return nil   // expected — Stop() closed the listener
    default:
        log.Printf("Accept error: %v", err)
        continue     // unexpected — log and keep going
    }
}
```

When `Stop` is called, it closes `s.listener`. The next call to `ln.Accept()` returns an immediate error. Without the `select`, this error would be logged as unexpected and the loop would continue forever spinning. The `select` distinguishes "shutdown was requested" from "something went wrong."

`select { case <-s.quit: ... default: ... }` is a **non-blocking channel check**: if `s.quit` is closed (i.e. readable), take the first case. Otherwise take the `default` branch immediately.

### Goroutine per connection

```go
go func(c net.Conn) {
    NewConnHandler(c, s.memory).Handle()
}(conn)
```

Each connection gets its own goroutine. This is the canonical Go concurrency pattern for network servers. Goroutines start with a ~2 KB stack and scale to millions. The cost per goroutine is negligible compared to a thread.

**Why pass `conn` as a parameter?** This is the loop variable capture fix. If the closure captured `conn` directly:

```go
go func() { NewConnHandler(conn, ...) }()  // WRONG
```

By the time the goroutine runs, `conn` may have been overwritten by the next iteration of the `for` loop. Passing it as a parameter freezes the current value.

### Tracking clients

```go
s.mu.Lock()
s.clients = append(s.clients, conn)
s.mu.Unlock()
```

The `clients` slice is shared between the accept loop (appending) and `Stop` (iterating). `sync.Mutex` (not `RWMutex`) is used here because appends are as frequent as reads — there is no read-heavy pattern to exploit.

---

## 8.4 Graceful Shutdown

```go
func (s *EzCacheServer) Stop() {
    close(s.quit)           // signal the accept loop to exit
    if s.listener != nil {
        s.listener.Close()  // unblock Accept()
    }
    s.mu.Lock()
    clients := s.clients
    s.mu.Unlock()

    // Close all client connections concurrently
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

### The shutdown sequence

1. `close(s.quit)` broadcasts the shutdown signal.
2. `s.listener.Close()` makes the blocked `ln.Accept()` return an error.
3. The accept loop's `select` case `<-s.quit` fires and `Start` returns.
4. All client connections are closed concurrently (each `conn.Close()` is a system call — parallelising it reduces shutdown time proportionally to the number of connections).
5. `wg.Wait()` blocks until all goroutines have completed their `Close`.

### `sync.WaitGroup`

```go
var wg sync.WaitGroup

wg.Add(1)      // register one goroutine
go func() {
    defer wg.Done()   // decrement counter when done
    doWork()
}()

wg.Wait()      // block until counter reaches 0
```

`WaitGroup` is the standard tool for waiting on a group of goroutines to finish. The pattern is always: `Add` before launching the goroutine, `Done` deferred inside the goroutine, `Wait` after all goroutines are launched.

---

## 8.5 Database Restore on Startup

```go
func (s *EzCacheServer) restoreDB() {
    data, err := os.ReadFile(core.DatFileNameAtCurrPath)
    if err != nil {
        if os.IsNotExist(err) {
            log.Println("Backup file not found, nothing to restore")
            return
        }
        log.Printf("Error reading backup file: %v", err)
        return
    }

    parts := strings.SplitN(string(data), core.Separator, 2)
    if len(parts) != 2 {
        log.Println("Backup file malformed, skipping restore")
        return
    }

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
    ...
}
```

### `os.ReadFile`

Reads the entire file into a `[]byte` in one call. Simple and correct for files that fit in memory. For very large backup files, streaming would be necessary — but for a learning project, this is fine.

### `os.IsNotExist(err)`

Checks whether an error from the `os` package indicates a missing file. Do not compare `err.Error()` strings — they vary by OS. Always use `os.IsNotExist` (or `errors.Is(err, os.ErrNotExist)` in newer code).

### Parallel JSON unmarshal

The two JSON segments are independent. Two goroutines unmarshal them simultaneously. `WaitGroup` synchronises their completion before the results are used. This pattern (parallel independent work → wait → use results) appears throughout the codebase.

### Variable declarations with grouped `var`

```go
var (
    memMap map[string]*core.ValueWrapper
    expMap map[string]*core.ExpiryMetadata
    memErr error
    expErr error
    wg     sync.WaitGroup
)
```

Grouped `var` declarations are idiomatic when declaring several related variables together. Each gets its zero value: `nil` maps, `nil` errors, a zeroed `WaitGroup`.

---

## 8.6 The `net.Conn` Interface

`net.Conn` is an interface defined in the standard library:

```go
type Conn interface {
    Read(b []byte) (n int, err error)
    Write(b []byte) (n int, err error)
    Close() error
    LocalAddr() Addr
    RemoteAddr() Addr
    SetDeadline(t time.Time) error
    SetReadDeadline(t time.Time) error
    SetWriteDeadline(t time.Time) error
}
```

EzCache uses `Read`, `Write`, `Close`, and `RemoteAddr` (for logging). The interface lets you substitute a fake connection in tests — if you wanted to unit test `ConnHandler` without a real socket, you could pass in a struct that satisfies `net.Conn` using an in-memory buffer.

---

## 8.7 The `log` Package

```go
log.Println("Backup file not found, nothing to restore")  // timestamp + message + newline
log.Printf("Client connected: %s", conn.RemoteAddr())     // timestamp + formatted message
log.Fatalf("Server error: %v", err)                       // timestamp + message + os.Exit(1)
```

The default logger writes to stderr with a date/time prefix. `Fatalf` is only used in `main.go` for unrecoverable startup failures. In the server and handler code, `Printf` and `Println` are used for informational messages, and errors are returned (not logged) so the caller can decide what to do.

---

## Exercises

1. Run the server with `go run main.go`, then connect with `redis-cli -p 6379`. Issue 5 commands. Kill the server with Ctrl+C. Observe the log output during connection and shutdown.

2. What happens to the in-flight `ConnHandler.Handle` goroutines when `Stop` closes the client connections? Trace the call: `conn.Close()` → `Read` returns error → `Handle` returns → goroutine exits. Is there a race between `Stop` and the goroutine exiting?

3. The `clients` slice in `EzCacheServer` is never cleaned up — when a client disconnects normally, it stays in the slice. What happens to `Stop` if there are 1,000 disconnected clients in the slice? How would you fix this?

4. Change `Port` to `6380` and add a second `Start` call in `main.go` on port `6381`. What error do you expect? Run it.
