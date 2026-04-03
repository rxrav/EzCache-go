# Go Crash Course — Every Concept Used in EzCache-Go

This file is a self-contained reference. Each section explains one Go concept exactly as it appears in this codebase. Every code snippet is real code taken from the project.

---

## 1. Packages and Modules

### Package declaration
Every `.go` file starts with a package declaration. All files in the same directory must share the same package name.

```go
// core/constants.go
package core

// core/cmd/command.go
package cmd

// main.go
package main   // the special name that makes a binary
```

A **package** is the unit of code organisation. A **module** is the unit of distribution (defined by `go.mod`).

```go
// go.mod
module github.com/rxrav/ezcache-go

go 1.22
```

`github.com/rxrav/ezcache-go` is the module path. Other packages within the module import each other using this prefix:

```go
import "github.com/rxrav/ezcache-go/core"
import "github.com/rxrav/ezcache-go/core/cmd"
```

### Exported vs unexported identifiers
A name starting with an uppercase letter is **exported** (public). Lowercase is **unexported** (private to the package).

```go
type Memory struct {       // exported — other packages can use this type
    mu         sync.RWMutex   // unexported — only accessible inside the core package
    mainMemory map[string]*ValueWrapper
}

func NewMemory() *Memory { ... }  // exported constructor
func (m *Memory) set(...) { ... } // unexported helper
```

---

## 2. Basic Types and Zero Values

Go has no `null` for value types. Every type has a **zero value** — the default when unassigned.

| Type | Zero value |
|------|-----------|
| `int`, `int64` | `0` |
| `string` | `""` (empty string) |
| `bool` | `false` |
| `pointer` (`*T`) | `nil` |
| `slice` (`[]T`) | `nil` |
| `map` | `nil` |
| `chan` | `nil` |

```go
// core/expiry_metadata.go
type ExpiryMetadata struct {
    SetAt    int64 `json:"setAt"`     // zero value: 0
    ValidFor int64 `json:"validFor"`  // zero value: 0
}
```

Zero values are important: a `nil` map panics on write but not on read, a `nil` slice can be appended to safely.

---

## 3. Constants and `iota`

```go
// core/constants.go
const (
    CRLF          = "\r\n"
    SimpleStr     = '+'
    MaxBufferSize = 4096
)
```

`const` values are computed at compile time and never change.

`iota` is a special counter that resets to 0 at the start of each `const` block and increments with each line:

```go
// core/value_type.go
type ValueType int

const (
    ValueTypeString ValueType = iota  // 0
    ValueTypeNumber                   // 1
    ValueTypeList                     // 2
)
```

This pattern is Go's idiomatic **enumeration**. The underlying type (`int`) carries the discriminator; the named constants carry the meaning.

---

## 4. Structs

A struct is a collection of named fields.

```go
// core/expiry_metadata.go
type ExpiryMetadata struct {
    SetAt    int64
    ValidFor int64
}

// Instantiation
em := &ExpiryMetadata{
    SetAt:    time.Now().UnixMilli(),
    ValidFor: timeoutMs,
}
```

### Struct tags
Backtick annotations on struct fields provide metadata for external packages (here, `encoding/json`):

```go
type ExpiryMetadata struct {
    SetAt    int64 `json:"setAt"`
    ValidFor int64 `json:"validFor"`
}
```

`json:"setAt"` tells the JSON encoder to use the key `"setAt"` instead of `"SetAt"` in the output.

### Struct embedding
One struct can embed another to inherit its fields and methods without subclassing:

```go
// core/cmd/set.go
type Set struct {
    Base       BaseCommand   // embedded struct
    optNxXx    string
    optExPx    string
    optTimeVal int64
}
```

`Set` now has direct access to `Base`'s fields and methods:

```go
c.Base.Build(args)
c.Base.Cmd   // access BaseCommand.Cmd through Set
c.Base.Args  // access BaseCommand.Args through Set
```

All command types (`Ping`, `Echo`, `Get`, `Set`, `Del`, ...) embed `BaseCommand` to share the command name and argument parsing logic.

---

## 5. Methods and Pointer Receivers

A method is a function with a receiver — a named type it operates on.

```go
// Value receiver — operates on a copy; cannot mutate the original
func (v ValueType) String() string { ... }

// Pointer receiver — operates on the original; can mutate it
func (m *Memory) PutData(key string, value *ValueWrapper) error { ... }
func (e *ValidationError) Error() string { return "VALERR " + e.msg }
```

**Rule of thumb used in this codebase**:
- Use a pointer receiver when the method modifies the struct (`PutData`, `Remove`).
- Use a pointer receiver when the struct is large and copying would be expensive (`Memory`).
- Use a value receiver for small, read-only types (`ValueType.String()`).

---

## 6. Interfaces

An interface defines a set of method signatures. Any type that implements all the methods *implicitly* satisfies the interface — no `implements` keyword needed.

```go
// core/cmd/command.go
type Command interface {
    Build(args []interface{}) Command
    Validate() error
    Execute(mem *core.Memory) (*core.ValueWrapper, error)
}
```

`Ping`, `Get`, `Set`, `Del`, etc. all satisfy `Command` because they each declare those three methods with matching signatures. `CommandHandler` can invoke any of them through the interface without knowing the concrete type.

### The `error` interface
`error` is a built-in interface with one method:

```go
type error interface {
    Error() string
}
```

Anything that has an `Error() string` method is an `error`. All four custom error types in this project satisfy it:

```go
// core/errors.go
func (e *ValidationError) Error() string    { return "VALERR " + e.msg }
func (e *WrongTypeError) Error() string     { return "WRONGTYPE " + e.msg }
func (e *UnknownCommandError) Error() string { return "UNKCMDERR " + e.msg }
func (e *EzCacheError) Error() string       { return fmt.Sprintf("ERR %s", e.msg) }
```

### Interface as `any` / `interface{}`
`any` (alias for `interface{}`) accepts a value of any type:

```go
// core/value_wrapper.go
type ValueWrapper struct {
    Value     any        // could be string, int, or []string
    ValueType ValueType  // discriminator
}
```

---

## 7. Pointers

A pointer holds the memory address of a value. `*T` is the type "pointer to T". `&x` takes the address of `x`. `*p` dereferences a pointer.

```go
// Returning a pointer — caller gets the actual object, not a copy
func NewMemory() *Memory {
    return &Memory{
        mainMemory:     make(map[string]*ValueWrapper),
        expiryMetadata: make(map[string]*ExpiryMetadata),
    }
}

// Pointer parameter — function can modify the caller's value
func (m *Memory) PutData(key string, value *ValueWrapper) error {
    m.mainMemory[key] = value
    return nil
}
```

### Nil pointers
A pointer's zero value is `nil`. Dereferencing `nil` panics. Always check:

```go
// core/cmd/get.go
obj, expMd := mem.GetWithExpiry(key)
if obj == nil {
    return nil, nil  // key does not exist — safe return
}
```

---

## 8. Multiple Return Values

Functions can return more than one value. The convention for fallible functions is `(result, error)`:

```go
func (m *Memory) PutData(key string, value *ValueWrapper) error { ... }

func (c *Get) Execute(mem *core.Memory) (*core.ValueWrapper, error) { ... }

// Caller checks the error before using the result
res, err := c.Execute(mem)
if err != nil {
    return "", err
}
```

### Discarding a return value with `_`
```go
// client/client.go — ignore byte count, only check error
if _, err := c.conn.Write([]byte(message)); err != nil {
    return "", err
}
```

---

## 9. Error Handling

Errors in Go are values. There are no exceptions.

```go
// Idiomatic pattern: handle immediately, return early
conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
if err != nil {
    return fmt.Errorf("connection failed: %w", err)
}
// conn is safe to use here
```

### `fmt.Errorf` and `%w` (error wrapping)
`%w` wraps an error so callers can unwrap it:

```go
// client/client.go
return fmt.Errorf("max connection attempts exceeded for client %s: %w", c.Name, err)
```

### `errors.As` — type-specific error handling
`errors.As` checks whether an error in the chain is of a specific type:

```go
// core/cmd/command_handler.go — conceptual usage
var valErr *core.ValidationError
if errors.As(err, &valErr) {
    // handle validation error specifically
}
```

### `log.Fatalf` — fatal error in main
```go
// main.go
if err := s.Start(); err != nil {
    log.Fatalf("Server error: %v", err)  // prints and calls os.Exit(1)
}
```

---

## 10. `defer`

`defer` schedules a function call to run when the surrounding function returns — regardless of whether it returns normally or via a panic. Used extensively for cleanup.

```go
// core/memory.go — unlock always runs even if the function panics
func (m *Memory) Get(key string) *ValueWrapper {
    m.mu.RLock()
    defer m.mu.RUnlock()   // ← runs when Get() returns
    return m.mainMemory[key]
}

// server/conn_handler.go
func (h *ConnHandler) Handle() {
    defer h.conn.Close()   // ← socket closed when Handle() returns, no matter how
    ...
}
```

**Rule**: always `defer` an unlock or `Close` immediately after the corresponding lock or open. Never have a code path that forgets to unlock.

---

## 11. Slices

A slice is a dynamically-sized view into an array: `(pointer, length, capacity)`.

```go
// Create with make — length 0, capacity 10
buf := make([]byte, core.MaxBufferSize)   // length==MaxBufferSize, capacity==MaxBufferSize

// Append
newList = append(reversed, existing...)   // spread operator: unpack a slice into args

// Slice a slice [low:high] — includes low, excludes high
list[start : end+1]

// Range over a slice
for i, v := range newItems {
    reversed[len(newItems)-1-i] = v
}
```

### `nil` slice vs empty slice
```go
var s []string        // nil slice  — s == nil is true,  len(s) == 0
s = []string{}        // empty slice — s == nil is false, len(s) == 0
s = make([]string, 0) // empty slice — same as above
```

Both can be appended to. The difference matters for JSON encoding (`null` vs `[]`).

---

## 12. Maps

A map is an unordered collection of key-value pairs.

```go
// core/memory.go
mainMemory     map[string]*ValueWrapper
expiryMetadata map[string]*ExpiryMetadata

// Must be initialised with make before use
m.mainMemory = make(map[string]*ValueWrapper)

// Write
m.mainMemory[key] = value

// Read — second return value is false if key absent
v, ok := m.mainMemory[key]

// Delete
delete(m.mainMemory, key)

// Iterate
for k, v := range m.mainMemory {
    snap[k] = v
}
```

**Important**: accessing a `nil` map panics on write. A `nil` map returns zero values on read (no panic). Always `make` or assign before writing.

---

## 13. Type Assertions and Type Switches

A type assertion extracts the concrete value from an interface:

```go
// Panics if obj.Value is not a string
v := obj.Value.(string)

// Safe form — ok is false instead of panicking
v, ok := obj.Value.(string)
```

In EzCache, `ValueWrapper.Value` is `any`. Every command that reads it uses a type assertion:

```go
// core/cmd/get.go
switch obj.ValueType {
case core.ValueTypeString:
    return &core.ValueWrapper{Value: obj.Value.(string), ValueType: core.ValueTypeString}, nil
case core.ValueTypeNumber:
    return &core.ValueWrapper{Value: obj.Value.(int), ValueType: core.ValueTypeNumber}, nil
}
```

A **type switch** tests multiple possible concrete types:

```go
// core/value_wrapper.go — UnmarshalJSON
switch j.ValueType {
case "STRING":
    var s string
    json.Unmarshal(j.Value, &s)
    v.Value = s
case "NUMBER":
    var n int
    json.Unmarshal(j.Value, &n)
    v.Value = n
case "LIST":
    var l []string
    json.Unmarshal(j.Value, &l)
    v.Value = l
}
```

---

## 14. Goroutines

A goroutine is a lightweight concurrently-executing function. Prefix any function call with `go`:

```go
// server/server.go — one goroutine per connection
go func(c net.Conn) {
    NewConnHandler(c, s.memory).Handle()
}(conn)

// server/conn_handler.go — writer goroutine
go func() {
    defer close(writerDone)
    for resp := range responses {
        h.conn.Write([]byte(resp))
    }
}()
```

Goroutines are multiplexed onto OS threads by the Go runtime. They start with a ~2 KB stack that grows as needed. Creating thousands is normal and cheap.

### Closures in goroutines
The anonymous function above is a **closure** — it captures variables from the enclosing scope. Be careful with loop variables:

```go
// BUG — all goroutines close the same 'c' (loop variable captured by reference)
for _, c := range clients {
    go func() { c.Close() }()
}

// CORRECT — pass as parameter to capture the current value
for _, c := range clients {
    go func(conn net.Conn) { conn.Close() }(c)
}
```

This exact fix is used in `server.Stop`.

---

## 15. Channels

A channel is a typed pipe for communicating between goroutines.

```go
// Unbuffered — send blocks until a receiver is ready
ch := make(chan string)

// Buffered — send is non-blocking up to capacity
responses := make(chan string, 64)

// Send
responses <- resp

// Receive
msg := <-responses

// Range — receives until the channel is closed
for resp := range responses {
    h.conn.Write([]byte(resp))
}

// Close — signals no more values will be sent
close(responses)
```

### Done channel pattern
A `chan struct{}` (zero-size type) is used as a signal — the value is irrelevant, only the closing matters:

```go
// server/server.go
quit     chan struct{}      // shutdown signal

// Stop() signals all goroutines to exit
close(s.quit)

// Accept loop checks if quit was closed
select {
case <-s.quit:
    return nil  // clean shutdown
default:
    log.Printf("Accept error: %v", err)
}
```

### `writerDone` — waiting for a goroutine to finish
```go
// server/conn_handler.go
writerDone := make(chan struct{})
go func() {
    defer close(writerDone)   // signals when the goroutine exits
    for resp := range responses {
        h.conn.Write([]byte(resp))
    }
}()

// After the reader finishes:
close(responses)    // tell the writer no more data is coming
<-writerDone        // block until the writer has flushed everything
```

---

## 16. `select`

`select` waits on multiple channel operations simultaneously — like a switch for channels:

```go
// server/server.go — distinguish a shutdown close from a real error
conn, err := ln.Accept()
if err != nil {
    select {
    case <-s.quit:
        return nil   // quit channel was closed: expected, clean exit
    default:
        log.Printf("Accept error: %v", err)
        continue     // real error, keep looping
    }
}
```

The `default` branch runs immediately if no channel is ready — making this a non-blocking check.

---

## 17. `sync.RWMutex`

Protects shared data from concurrent access. Two lock modes:

```go
// Multiple goroutines can hold RLock at the same time
m.mu.RLock()
defer m.mu.RUnlock()
// ... safe to read

// Only one goroutine can hold Lock; it blocks until all RLocks are released
m.mu.Lock()
defer m.mu.Unlock()
// ... safe to read and write
```

In `Memory`, every public method acquires the appropriate lock:
- Read methods (`Get`, `Has`, `GetWithExpiry`, `HasMany`) → `RLock`
- Write methods (`PutData`, `Remove`, `RemoveMany`, `FullFlush`) → `Lock`

This allows multiple `GET` requests to execute in parallel, while any `SET` or `DEL` gets a clean exclusive window.

---

## 18. `sync.WaitGroup`

Waits for a collection of goroutines to finish:

```go
// core/cmd/save.go
var wg sync.WaitGroup

wg.Add(2)                    // we will wait for 2 goroutines
go func() {
    defer wg.Done()          // decrement counter when done
    memData, memErr = json.Marshal(memSnap)
}()
go func() {
    defer wg.Done()
    expData, expErr = json.Marshal(expSnap)
}()
wg.Wait()                    // blocks until counter reaches 0
```

The same pattern is used in `restoreDB` (parallel unmarshaling) and `Stop` (parallel connection teardown).

---

## 19. `sync.Once`

Executes a function exactly once, no matter how many goroutines call it simultaneously:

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

All 35 integration tests call `getServer`. The server starts exactly once. `sync.Once` handles the race-safe initialisation internally.

---

## 20. `sync.Mutex`

The exclusive version of `RWMutex` — only one goroutine can hold it at any time, regardless of whether it's reading or writing:

```go
// server/server.go — protects the clients slice
type EzCacheServer struct {
    mu      sync.Mutex
    clients []net.Conn
}

// Adding a client
s.mu.Lock()
s.clients = append(s.clients, conn)
s.mu.Unlock()

// Reading the clients list during shutdown
s.mu.Lock()
clients := s.clients
s.mu.Unlock()
```

Use `sync.Mutex` (not `RWMutex`) when reads are rare, the critical section is trivially short, or the structure is too small to benefit from read-parallelism.

---

## 21. The `net` Package — TCP Networking

```go
// server/server.go — listen for connections
ln, err := net.Listen("tcp", fmt.Sprintf(":%d", Port))

// Accept a connection — blocks until a client connects
conn, err := ln.Accept()  // conn is net.Conn

// client/client.go — connect to a server
conn, err := net.DialTimeout("tcp", addr, 2*time.Second)

// Send data
conn.Write([]byte(message))

// Receive data (blocks until data arrives or connection closes)
n, err := conn.Read(buf)

// Close the connection
conn.Close()

// Helper: format host:port safely (handles IPv6)
addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
```

`net.Conn` is an interface. `conn.Read` and `conn.Write` go through the OS TCP stack. They can return partial results — `Read` may return fewer bytes than the buffer size, and `Write` may not send everything in one call.

---

## 22. `io.EOF`

`io.EOF` is the sentinel error value that signals **clean end-of-stream** — the remote end closed the connection normally:

```go
// server/conn_handler.go
n, err := h.conn.Read(buf)
if err != nil {
    if err != io.EOF {
        log.Printf("Read error: %v", err)  // unexpected error
    }
    break  // either EOF or error — stop reading
}
```

Always distinguish `io.EOF` (expected, graceful close) from other errors (network reset, timeout).

---

## 23. `encoding/json`

Converts Go values to JSON bytes and back.

```go
// Marshal: Go → JSON bytes
memData, err := json.Marshal(memSnap)

// Unmarshal: JSON bytes → Go value
var memMap map[string]*core.ValueWrapper
err := json.Unmarshal([]byte(parts[0]), &memMap)
```

### Custom marshal/unmarshal
When the default behaviour is wrong (e.g. `interface{}` round-trips `int` as `float64`), implement the `json.Marshaler` / `json.Unmarshaler` interfaces:

```go
// core/value_wrapper.go
func (v ValueWrapper) MarshalJSON() ([]byte, error) {
    raw, err := json.Marshal(v.Value)
    ...
    return json.Marshal(valueWrapperJSON{
        Value:     raw,
        ValueType: v.ValueType.String(),
    })
}

func (v *ValueWrapper) UnmarshalJSON(data []byte) error {
    var j valueWrapperJSON
    if err := json.Unmarshal(data, &j); err != nil {
        return err
    }
    switch j.ValueType {
    case "NUMBER":
        var n int
        json.Unmarshal(j.Value, &n)
        v.Value = n
    ...
    }
    return nil
}
```

### `json.RawMessage`
Used to defer decoding a JSON field until the type is known:

```go
type valueWrapperJSON struct {
    Value     json.RawMessage `json:"value"`      // raw bytes, not yet decoded
    ValueType string          `json:"valueType"`
}
```

---

## 24. `os` Package — File I/O

```go
// Read entire file into memory
data, err := os.ReadFile(core.DatFileNameAtCurrPath)
if os.IsNotExist(err) {
    // file doesn't exist yet — not an error on first boot
}

// Write entire file atomically (creates or truncates)
err := os.WriteFile(core.DatFileNameAtCurrPath, []byte(content), 0644)
//                                                                 ↑ Unix permission bits: owner rw, group r, other r
```

---

## 25. String Manipulation

```go
import (
    "fmt"
    "strconv"
    "strings"
)

// Format a string
fmt.Sprintf("%c%d%s%s%s", BulkStr, len(*str), CRLF, *str, CRLF)

// Split
parts := strings.SplitN(string(data), core.Separator, 2)  // at most 2 parts

// Case-insensitive comparison
strings.EqualFold(c.Base.Cmd, "SET")   // true for "set", "SET", "Set"

// Upper/lower case
strings.ToUpper(arg)

// Contains
strings.ContainsRune(*str, CR)

// Build a string incrementally (avoids allocating many intermediate strings)
var sb strings.Builder
sb.WriteString(fmt.Sprintf("*%d\r\n", len(parts)))
result := sb.String()

// String ↔ int conversion
n, err := strconv.Atoi("42")    // string → int
s := strconv.Itoa(42)           // int → string
n, err := strconv.ParseInt("42", 10, 64)  // string → int64 (base 10, 64-bit)
```

---

## 26. `time` Package

```go
import "time"

// Current time as Unix milliseconds
time.Now().UnixMilli()

// Pause execution for a duration
time.Sleep(200 * time.Millisecond)

// Timeout for a network dial
net.DialTimeout("tcp", addr, 2*time.Second)
```

---

## 27. `log` Package

Simple levelled logging to stderr:

```go
log.Println("Data restored from backup file")             // informational
log.Printf("Client connected: %s", conn.RemoteAddr())    // formatted
log.Printf("Error: %v", err)                             // %v formats any value
log.Fatalf("Server error: %v", err)                      // prints + os.Exit(1)
```

---

## 28. `fmt` Package Error Creation

```go
// Simple error
fmt.Errorf("empty command")

// Formatted error
fmt.Errorf("max connection attempts exceeded for client %s: %w", c.Name, err)
//                                                                 ^^ wraps underlying error

// Formatted string (not an error)
fmt.Sprintf(":%d", Port)
```

---

## 29. Variadic Functions

A variadic parameter accepts zero or more arguments of the same type:

```go
// core/serializer.go — a variadic parameter would look like:
// func buildCmd(parts ...string) string

// server/integration_test.go
func buildCmd(parts ...string) string {
    var sb strings.Builder
    sb.WriteString(fmt.Sprintf("*%d\r\n", len(parts)))
    for _, p := range parts {
        sb.WriteString(fmt.Sprintf("$%d\r\n%s\r\n", len(p), p))
    }
    return sb.String()
}

// Calling a variadic function
buildCmd("SET", "key", "value")

// Spreading a slice into a variadic call
newList = append(reversed, existing...)  // `...` unpacks `existing`
```

---

## 30. `t.Helper()` in Tests

Marks a function as a test helper. When a helper calls `t.Fatal` or `t.Error`, the failure is reported at the call site (the test function), not inside the helper:

```go
// server/integration_test.go
func newClient(t *testing.T, name string) *client.TestClient {
    t.Helper()                   // errors reported at the test, not here
    c := client.NewTestClient(name)
    if err := c.TryConnect(); err != nil {
        t.Fatalf("...")
    }
    return c
}
```

---

## 31. Table-Driven Tests

The standard Go testing pattern for many similar input/output cases:

```go
// core/serializer_test.go — conceptual shape
tests := []struct {
    name     string
    input    string
    expected string
}{
    {"simple string", "OK", "+OK\r\n"},
    {"empty string", "", "$0\r\n\r\n"},
}

for _, tt := range tests {
    t.Run(tt.name, func(t *testing.T) {
        got := s.SerializeString(&tt.input, false)
        if got != tt.expected {
            t.Errorf("got %q, want %q", got, tt.expected)
        }
    })
}
```

`t.Run` creates a named subtest. Running `go test -run TestSerialize/simple_string` targets just that one case.

---

## Quick-Reference: Concept → File

| Concept | File |
|---------|------|
| `iota` enum | `core/value_type.go` |
| Struct fields and tags | `core/expiry_metadata.go` |
| Struct embedding | `core/cmd/set.go`, `core/cmd/command.go` |
| Interface definition | `core/cmd/command.go` |
| Custom error types | `core/errors.go` |
| `any` / `interface{}` | `core/value_wrapper.go` |
| Custom JSON marshal | `core/value_wrapper.go` |
| `json.RawMessage` | `core/value_wrapper.go` |
| `sync.RWMutex` | `core/memory.go` |
| Atomic multi-field operations | `core/memory.go` (`GetWithExpiry`, `PutDataWithExpiry`, ...) |
| `defer` | Every file with a lock or `Close` |
| Multiple return values | `core/cmd/get.go`, `core/memory.go` |
| Type assertion | `core/cmd/get.go`, `core/cmd/incr.go` |
| Type switch | `core/value_wrapper.go` (UnmarshalJSON) |
| `strings` package | `core/deserializer.go`, `core/cmd/*.go` |
| `strconv` | `core/cmd/set.go`, `core/deserializer.go` |
| Goroutines + closures | `server/server.go`, `server/conn_handler.go` |
| Buffered channel | `server/conn_handler.go` |
| Done channel pattern | `server/server.go` (quit), `server/conn_handler.go` (writerDone) |
| `select` | `server/server.go` |
| `sync.WaitGroup` | `core/cmd/save.go`, `server/server.go` |
| `sync.Once` | `server/integration_test.go` |
| `sync.Mutex` | `server/server.go` |
| `net.Listen` / `Accept` / `Dial` | `server/server.go`, `client/client.go` |
| `io.EOF` | `server/conn_handler.go` |
| `os.ReadFile` / `WriteFile` | `server/server.go`, `core/cmd/save.go` |
| `log.Printf` / `log.Fatalf` | `main.go`, `server/server.go`, `server/conn_handler.go` |
| Variadic functions | `server/integration_test.go` (buildCmd) |
| `t.Helper()` | `server/integration_test.go` |
| Table-driven tests | `core/serializer_test.go`, `core/deserializer_test.go` |
