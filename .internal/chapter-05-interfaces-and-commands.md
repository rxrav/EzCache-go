# Chapter 5 — Interfaces and the Command Pattern

## Chapter Goal

This chapter is the pivot point of the series. We have a data model and a codec. Now we need an architecture for the 14 commands without writing 14 versions of the same dispatch code. The answer is Go interfaces and the Strategy pattern.

---

## 5.1 The Problem Without Interfaces

Imagine writing `CommandHandler.dispatch` without interfaces:

```go
// Without an interface — every command is a special case
func dispatch(cmdName string, args []interface{}, mem *Memory) string {
    switch cmdName {
    case "PING":
        // inline ping logic
        return "+PONG\r\n"
    case "SET":
        // 40 lines of set logic inline
        ...
    case "GET":
        // get logic inline
        ...
    // 11 more cases
    }
}
```

Problems:
- One 200-line function that does everything.
- Adding a command requires modifying this function.
- Testing a single command requires setting up the whole dispatcher.
- The validate/execute separation (which gives early error returns) must be reimplemented per command.

---

## 5.2 Defining the Interface

```go
// core/cmd/command.go
type Command interface {
    Build(args []interface{}) Command
    Validate() error
    Execute(mem *core.Memory) (*core.ValueWrapper, error)
}
```

An interface in Go is a **set of method signatures**. Any type that provides these three methods — with exactly these parameter types and return types — *implicitly* satisfies `Command`. No registration, no `implements` keyword.

### Why these three methods?

The lifecycle of every Redis command is identical:

1. **Build** — populate the command struct from the raw argument array. `args[0]` is the command name, `args[1:]` are the arguments.
2. **Validate** — check argument count and types. Return an error immediately if invalid. *No mutation of Memory happens here.*
3. **Execute** — run the actual operation against the memory store.

Separating Validate from Execute makes the code easier to test (you can test validation without a Memory) and easier to reason about (Execute never needs to check basic argument validity — that work is already done).

---

## 5.3 `BaseCommand` — Shared State via Struct Embedding

All 14 commands need access to the command name and the string arguments. Rather than repeating two fields in every command struct, we define `BaseCommand` once:

```go
type BaseCommand struct {
    Cmd  string
    Args []string
}

func (b *BaseCommand) Build(args []interface{}) {
    if len(args) == 0 {
        return
    }
    b.Cmd = toString(args[0])
    b.Args = make([]string, len(args)-1)
    for i := 1; i < len(args); i++ {
        b.Args[i-1] = toString(args[i])
    }
}
```

`BaseCommand.Build` converts `[]interface{}` from the deserializer into typed `string` fields.

Each command **embeds** `BaseCommand`:

```go
type Ping struct{ Base BaseCommand }
type Set struct {
    Base       BaseCommand
    optNxXx    string
    optExPx    string
    optTimeVal int64
}
```

Embedding (not the same as Go generics) gives the embedding struct direct access to the embedded struct's fields and methods. `c.Base.Build(args)` calls `BaseCommand.Build`. `c.Base.Cmd` accesses the parsed command name. `c.Base.Args` accesses the arguments.

---

## 5.4 The Simplest Command: PING

```go
// core/cmd/ping.go
type Ping struct{ Base BaseCommand }

func (c *Ping) Build(args []interface{}) Command {
    c.Base.Build(args)
    return c
}

func (c *Ping) Validate() error {
    if !strings.EqualFold(c.Base.Cmd, "PING") {
        return core.NewValidationError("Not correct use of 'ping' command!")
    }
    return nil
}

func (c *Ping) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    return &core.ValueWrapper{Value: "PONG", ValueType: core.ValueTypeString}, nil
}
```

`PING` needs no arguments and always returns `PONG`. Its Validate only checks it was built with the right command name (a safety guard). Its Execute ignores `mem` entirely.

### `strings.EqualFold`

```go
strings.EqualFold("PING", "ping")  // true
strings.EqualFold("PING", "Ping")  // true
```

`EqualFold` is case-insensitive string comparison. Redis commands are case-insensitive — `PING`, `ping`, and `Ping` are all valid.

---

## 5.5 ECHO — One Argument

```go
func (c *Echo) Validate() error {
    if !strings.EqualFold(c.Base.Cmd, "ECHO") {
        return core.NewValidationError("Not correct use of 'echo' command!")
    }
    if len(c.Base.Args) != 1 {
        return core.NewValidationError("Wrong number of args for echo")
    }
    return nil
}

func (c *Echo) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    return &core.ValueWrapper{Value: c.Base.Args[0], ValueType: core.ValueTypeString}, nil
}
```

Validate rejects any call that does not have exactly one argument. Execute returns it unchanged. The response will be a bulk string (ECHO uses `SerializeString(&v, true)` in the command handler).

---

## 5.6 Custom Error Types

```go
// core/errors.go
type ValidationError struct{ msg string }
func NewValidationError(msg string) *ValidationError { return &ValidationError{msg: msg} }
func (e *ValidationError) Error() string { return "VALERR " + e.msg }

type WrongTypeError struct{ msg string }
func NewWrongTypeError(msg string) *WrongTypeError { return &WrongTypeError{msg: msg} }
func (e *WrongTypeError) Error() string { return "WRONGTYPE " + e.msg }

type UnknownCommandError struct{ msg string }
func NewUnknownCommandError(msg string) *UnknownCommandError { return &UnknownCommandError{msg: msg} }
func (e *UnknownCommandError) Error() string { return "UNKCMDERR " + e.msg }

type EzCacheError struct{ msg string }
func NewEzCacheError(msg string) *EzCacheError { return &EzCacheError{msg: msg} }
func (e *EzCacheError) Error() string { return fmt.Sprintf("ERR %s", e.msg) }
```

Each type is a struct with a private `msg` field, a constructor (`New...`), and an `Error()` method. All four satisfy the built-in `error` interface.

### Why typed errors instead of `fmt.Errorf`?

`fmt.Errorf("some message")` creates an anonymous error value. The only thing you can do with it is read the message string. A typed error can be inspected with `errors.As`:

```go
var valErr *core.ValidationError
if errors.As(err, &valErr) {
    // client sent bad arguments — reply with -VALERR
}
var wrongType *core.WrongTypeError
if errors.As(err, &wrongType) {
    // client used wrong command type — reply with -WRONGTYPE
}
```

`CommandHandler.dispatch` uses this to produce the correct RESP2 error prefix for each error class, matching Redis's own error taxonomy.

---

## 5.7 CommandHandler — The Dispatcher

```go
type CommandHandler struct {
    Serializer   *core.Resp2Serializer
    Deserializer *core.Resp2Deserializer
    Memory       *core.Memory
}

func (h *CommandHandler) HandleCommand(command string) (string, bool) {
    // 1. Confirm it's an array
    if len(command) == 0 || command[0] != core.Array {
        return h.Serializer.SerializeError(...), false
    }
    // 2. Deserialize
    args, err := h.Deserializer.DeserializeArray(command)
    ...
    // 3. Extract command name
    cmdName := strings.ToUpper(fmt.Sprintf("%v", args[0]))
    // 4. EXIT is special — signals disconnect
    if cmdName == "EXIT" {
        return "", true
    }
    // 5. Dispatch
    resp, cmdErr := h.dispatch(cmdName, args)
    ...
}
```

`HandleCommand` returns two values: the RESP2 response string and a boolean (`true` means "disconnect this client"). The `EXIT` command uses the boolean rather than returning a response.

### The `dispatch` function

```go
func (h *CommandHandler) dispatch(cmdName string, args []interface{}) (string, error) {
    switch cmdName {
    case "PING":
        c := &Ping{}
        c.Base.Build(args)
        if err := c.Validate(); err != nil {
            return "", err
        }
        res, err := c.Execute(mem)
        ...
    case "SET":
        c := &Set{}
        c.Base.Build(args)
        if err := c.Validate(); err != nil {
            return "", err
        }
        ...
    }
}
```

Every case follows the exact same pattern: allocate the command struct, Build, Validate, Execute, serialize the result. The `Command` interface means we could reduce this to a generic function — but the extra type information (which serializer call to make for the result) means a per-case block is still clearer.

For zero external dependencies and full type transparency, this is an appropriate trade-off.

---

## 5.8 Testing Commands in Isolation

`core/cmd/command_handler_test.go` contains 36 tests. They all follow this pattern:

```go
func TestPing(t *testing.T) {
    mem := core.NewMemory()
    h := cmd.NewCommandHandler(mem)

    resp, disconnect := h.HandleCommand("*1\r\n$4\r\nPING\r\n")
    if disconnect {
        t.Fatal("unexpected disconnect")
    }
    if resp != "+PONG\r\n" {
        t.Errorf("got %q, want %q", resp, "+PONG\r\n")
    }
}
```

No TCP. No goroutines. Just a `Memory` and a `CommandHandler`. The test inputs are raw RESP2 strings, and the assertions are raw RESP2 strings. You can verify each expected value by looking up the RESP2 spec.

### `t.Fatal` vs `t.Error`

- `t.Error` / `t.Errorf` — marks the test as failed, continues running.
- `t.Fatal` / `t.Fatalf` — marks the test as failed, stops the current test function immediately.

Use `Fatal` when later assertions would be meaningless without the earlier one passing. In the test above, there's no point checking the response string if `disconnect` is wrongly `true`.

---

## 5.9 The Validate → Execute Boundary

An important design principle in this codebase: **`Execute` never validates basic argument structure**. That is `Validate`'s job. The result is that `Execute` implementations are clean business logic with no defensive guard boilerplate:

```go
// Execute can assume:
// - c.Base.Args has the right count  (Validate checked this)
// - the command name matches         (Validate checked this)
// - numeric arguments are parseable  (Validate parsed and stored them)
func (c *Set) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    key := c.Base.Args[0]    // safe: Validate ensured len >= 2
    val := c.Base.Args[1]    // safe
    ...
}
```

`Lrange.Validate` even parses the index arguments and stores them on the struct:

```go
func (c *Lrange) Validate() error {
    start, err := strconv.Atoi(c.Base.Args[1])
    if err != nil {
        return core.NewValidationError("...")
    }
    c.startIdx = start   // stored for Execute to use
    ...
}
```

`Execute` then uses `c.startIdx` directly — no re-parsing, no error to handle.

---

## Exercises

1. Implement a `NOOP` command that takes no arguments and returns `+OK\r\n`. Add it to the dispatch switch. Write a test.

2. What does `HandleCommand("*0\r\n")` return — i.e. an empty array command? Trace the code and find where the error is produced.

3. The `Build` method returns `Command` (the interface). Why? What would break if it returned `*Ping` instead?

4. Add a second validation rule to `Ping`: if the first argument (if any) is `"HELLO"`, return a different greeting. Modify `Validate` and `Execute`. Write a test.
