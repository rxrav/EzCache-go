# Chapter 1 — Setting Up and Understanding the Problem

## What You Will Build

By the end of this series you will have a working TCP server that speaks the Redis RESP2 protocol, stores data in memory, supports 14 commands (PING, ECHO, SET, GET, EXISTS, DEL, INCR, DECR, LPUSH, RPUSH, LRANGE, FLUSHALL, SAVE, EXIT), expires keys on a TTL, persists data to disk, and handles hundreds of concurrent clients safely.

More importantly, you will understand *why* every piece is the way it is. This is not a tutorial that asks you to copy code. It is a tutorial that asks you to think first.

---

## 1.1 What Is Redis, Actually?

Strip away the marketing and Redis is this: a process that listens on a TCP port, reads text commands, mutates an in-memory dictionary, and writes text responses back. That is it.

The "magic" properties — low latency, high throughput, atomic operations — come from two decisions:
1. **Everything lives in RAM.** No disk round-trip on reads or writes (unless you ask).
2. **A single event loop handles commands sequentially.** No locks needed in the original C implementation because only one command runs at a time.

In Go we will make a different choice for #2: we will use goroutines (one per connection) and protect shared state with a mutex. This is idiomatic Go and will teach you the concurrency primitives that matter most in real-world services.

---

## 1.2 RESP2 — Redis Serialization Protocol

Before writing Go, learn the protocol. RESP2 is the wire format used by all Redis clients (redis-cli, Jedis, StackExchange.Redis, Lettuce).

Every RESP2 message starts with a **type byte**:

| First byte | Type | Example |
|-----------|------|---------|
| `+` | Simple string | `+OK\r\n` |
| `-` | Error | `-ERR unknown command\r\n` |
| `:` | Integer | `:42\r\n` |
| `$` | Bulk string (length-prefixed) | `$6\r\nfoobar\r\n` |
| `*` | Array | `*3\r\n$3\r\nSET\r\n$3\r\nkey\r\n$5\r\nvalue\r\n` |

Commands **always** arrive as RESP2 arrays. `SET mykey hello` on the wire is:

```
*3\r\n
$3\r\nSET\r\n
$5\r\nmykey\r\n
$5\r\nhello\r\n
```

Responses can be any type depending on the command:
- `PING` → `+PONG\r\n` (simple string)
- `SET` → `+OK\r\n` (simple string)
- `GET` → `$5\r\nhello\r\n` (bulk string) or `$-1\r\n` (null bulk string, key not found)
- `DEL` → `:1\r\n` (integer — number of keys deleted)
- `LRANGE` → `*2\r\n$1\r\na\r\n$1\r\nb\r\n` (array)

**Exercise before writing code**: Start a Redis server locally (or use `redis-cli` in Docker). Then connect with raw netcat:

```bash
nc localhost 6379
```

Type the following, pressing Enter after each line (type `\r\n` literally using Ctrl+V Ctrl+M in most terminals or just use a script):

```
*1\r\n$4\r\nPING\r\n
```

You should see `+PONG`. Manually type a `SET` and a `GET`. You are now a Redis client.

---

## 1.3 Go Modules — The Starting Point

A Go **module** is a collection of packages with a single `go.mod` file at the root.

```
EzCache-go/
  go.mod
  main.go
  core/
    constants.go
    ...
  server/
    server.go
    ...
```

Our `go.mod`:

```go
module github.com/rxrav/ezcache-go

go 1.22
```

The module path (`github.com/rxrav/ezcache-go`) is the import prefix for every package in this project. There are **no external dependencies** — everything is done with the Go standard library. This is intentional: the standard library covers everything we need, and keeping zero dependencies means you understand every line.

Create the module:

```bash
mkdir EzCache-go
cd EzCache-go
go mod init github.com/rxrav/ezcache-go
```

---

## 1.4 Packages and Visibility

Every `.go` file opens with a `package` declaration. All files in the same directory share one package name. Identifiers (types, functions, variables) starting with an uppercase letter are **exported** — visible to other packages. Lowercase is **unexported** — private.

```go
// Exported: other packages can use this
type Memory struct { ... }
func NewMemory() *Memory { ... }

// Unexported: only accessible inside the core package
func (m *Memory) set(key string, ...) { ... }
```

Our project has four packages:

| Package | Directory | Role |
|---------|-----------|------|
| `main` | `/` | Entry point — starts the server |
| `core` | `core/` | Data types, protocol codec, memory store |
| `cmd` | `core/cmd/` | Command implementations |
| `server` | `server/` | TCP server and connection handler |
| `client` | `client/` | Test-only TCP client |

---

## 1.5 The Entry Point

`main.go` is intentionally trivial:

```go
package main

import (
    "log"
    "github.com/rxrav/ezcache-go/server"
)

func main() {
    s := server.NewEzCacheServer()
    if err := s.Start(); err != nil {
        log.Fatalf("Server error: %v", err)
    }
}
```

This is good design: `main` does only the wiring. All logic lives in testable packages. Notice `log.Fatalf` — it prints the formatted message and calls `os.Exit(1)`. Use it only in `main` for unrecoverable startup failures.

To run:

```bash
go run main.go
```

---

## 1.6 Project Structure Walkthrough

Before writing any code, understand the directory layout and why it is shaped this way:

```
core/
  constants.go        ← RESP2 type bytes, buffer size, file name
  value_type.go       ← iota enum: STRING / NUMBER / LIST
  value_wrapper.go    ← the type that holds any stored value
  expiry_metadata.go  ← TTL data: when set, how long valid
  memory.go           ← the thread-safe in-memory store
  errors.go           ← four custom error types
  serializer.go       ← Go value → RESP2 bytes
  deserializer.go     ← RESP2 bytes → Go value
  cmd/
    command.go          ← Command interface + BaseCommand
    command_handler.go  ← dispatches raw strings to command objects
    ping.go, echo.go, get.go, set.go, ...  ← one file per command
server/
  server.go           ← TCP accept loop, restore, shutdown
  conn_handler.go     ← per-connection reader/writer pipeline
client/
  client.go           ← test-only TCP client
```

Notice the layering:
- `core` knows nothing about the network.
- `server` knows about the network but delegates command logic to `core/cmd`.
- `client` only exists to make integration tests readable.

This is the **dependency inversion** principle: high-level policy (commands) does not depend on low-level details (TCP).

---

## 1.7 How to Read the Rest of This Series

Each chapter focuses on one layer of the stack. The order mirrors the data flow:

```
Chapter 2  — data model (what we store)
Chapter 3  — serializer (how we encode responses)
Chapter 4  — deserializer (how we parse commands)
Chapter 5  — command interface (how commands are structured)
Chapter 6  — command implementations (what each command does)
Chapter 7  — Memory store (thread-safe access)
Chapter 8  — TCP server (network layer)
Chapter 9  — concurrency (goroutines, channels, pipelines)
Chapter 10 — persistence and integration testing
```

Read a chapter, then open the corresponding files in the project and read them fully. Run the tests after each chapter.

---

## Exercises

1. Write a minimal Go program (`hello/main.go`) with its own `go.mod` that imports nothing and prints `Hello, Redis!`. Run it with `go run main.go`. Understand the module boundary.

2. Using netcat or a raw TCP script of your choice, hand-craft the RESP2 encoding for the command `LRANGE mylist 0 -1`. Write out every byte including `\r\n` before looking at the deserializer code.

3. Open `core/constants.go`. What are the five RESP2 type bytes defined there? Match each to the table in section 1.2.

4. Why does `main.go` use `log.Fatalf` instead of `fmt.Println` + `os.Exit`? What does it add?
