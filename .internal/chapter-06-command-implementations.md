# Chapter 6 — Implementing the Commands

## Chapter Goal

We have the interface. Now we fill it in — 12 command implementations covering strings, integers, lists, and housekeeping. Each group introduces a new Go concept. Read the source files alongside this chapter.

---

## 6.1 Reading Strategy

For each command, ask these four questions before reading the code:

1. What does Redis document as the correct return value for each case (key exists, key absent, wrong type, out-of-range index)?
2. How many lock acquisitions does this command need?
3. Which `Memory` method(s) does it call?
4. What can go wrong during Validate vs during Execute?

Then read the code. If your answers match, you understand it.

---

## 6.2 GET — Reading a Value with Expiry

```go
// core/cmd/get.go
func (c *Get) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    key := c.Base.Args[0]
    obj, expMd := mem.GetWithExpiry(key)  // single RLock

    expired := expMd != nil && hasExpired(expMd)

    if obj == nil {
        return nil, nil   // key not found → null bulk string
    }
    if expired {
        mem.Remove(key)   // lazy deletion
        return nil, nil
    }
    switch obj.ValueType {
    case core.ValueTypeString:
        return &core.ValueWrapper{Value: obj.Value.(string), ...}, nil
    case core.ValueTypeNumber:
        return &core.ValueWrapper{Value: obj.Value.(int), ...}, nil
    default:
        return nil, core.NewWrongTypeError("Operation against a key holding the wrong kind of value")
    }
}
```

### Lazy expiry deletion

Redis does not run a background sweeper that deletes every expired key immediately. Instead, it deletes on access. When `GET` finds a key with an expired TTL, it deletes it and returns null. This is **lazy expiry** — it is simple, correct, and avoids a scanning goroutine. The downside: expired keys consume memory until they are accessed.

### `nil, nil` return

`GET` on a missing key returns `(nil, nil)` — no value, no error. The command handler converts this to `$-1\r\n` (null bulk string). This is a deliberate distinction from an error: a missing key is a normal outcome, not a failure.

### Type assertion inside Execute

```go
obj.Value.(string)
obj.Value.(int)
```

These are safe here because `Validate` is not involved — we check `obj.ValueType` first and only assert to the matching concrete type. If `ValueType == ValueTypeList` we return a `WrongTypeError` instead of asserting to `[]string`, matching Redis's own type-safety rules.

---

## 6.3 SET — Writing with Options

`SET` is the most complex command in the codebase due to its optional flags:

```
SET key value [NX|XX] [EX seconds|PX milliseconds]
```

- `NX` — set only if key does **not** exist
- `XX` — set only if key **does** exist
- `EX N` — expire after N seconds
- `PX N` — expire after N milliseconds

### Parse during Validate, not Execute

All option parsing happens in `Validate`:

```go
func (c *Set) Validate() error {
    ...
    for i := 2; i < n; i++ {
        arg := c.Base.Args[i]
        if isNxXx(arg) {
            c.optNxXx = strings.ToUpper(arg)
        } else if exPxMatch, _ := isExPx(arg); exPxMatch {
            c.optExPx = strings.ToUpper(arg)
            tv, err := strconv.ParseInt(c.Base.Args[i+1], 10, 64)
            if err != nil {
                return core.NewValidationError("Time value is not a number")
            }
            c.optTimeVal = tv
        }
    }
    return nil
}
```

`strconv.ParseInt(s, base, bitSize)` — parses with explicit base and bit size. `ParseInt(s, 10, 64)` → decimal string → `int64`. Use this instead of `Atoi` when you need `int64` or need to handle very large numbers.

### The `set()` helper

```go
func set(mem *core.Memory, key string, vw *core.ValueWrapper, timeoutMs int64) error {
    return mem.PutDataWithExpiry(key, vw, &core.ExpiryMetadata{
        SetAt:    time.Now().UnixMilli(),
        ValidFor: timeoutMs,
    })
}
```

This is an **unexported package-level function** — it cannot be called from outside the `cmd` package. It exists only to avoid repeating the same three lines in the NX, XX, and unconditional branches of `Execute`.

---

## 6.4 INCR / DECR — Safe Integer Mutation

```go
// core/cmd/incr.go
func (c *Incr) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    key := c.Base.Args[0]
    vw := mem.Get(key)

    var current int
    if vw == nil {
        current = 0   // key absent: treat as 0
    } else if vw.ValueType != core.ValueTypeNumber {
        return nil, core.NewWrongTypeError("value is not an integer or out of range")
    } else {
        current = vw.Value.(int)
    }

    newVal := current + 1
    mem.PutData(key, &core.ValueWrapper{Value: newVal, ValueType: core.ValueTypeNumber})
    return &core.ValueWrapper{Value: newVal, ValueType: core.ValueTypeNumber}, nil
}
```

### Redis semantics for INCR on missing key

Redis treats a missing key as `0` for integer operations. This is intentional — it allows counters to be used without an explicit initialisation step. `INCR visits` on a non-existent key sets `visits` to `1`.

### Type safety boundary

If `vw.ValueType != ValueTypeNumber` we return `WrongTypeError`. This matches Redis: `INCR` on a key holding a string like `"hello"` is an error, even though strings and integers are both stored as `int` / `string` in our model.

---

## 6.5 EXISTS / DEL — Variadic Keys

Both commands accept one or more keys. The key insight is that they must report counts accurately:

- `EXISTS key1 key2 key2` → `3` if `key1` and `key2` both exist (key2 counted twice)
- `DEL key1 key2` → `2` if both existed, `1` if only one did, `0` if neither

```go
// core/cmd/exists.go
func (c *Exists) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    count := mem.HasMany(c.Base.Args)
    return &core.ValueWrapper{Value: count, ValueType: core.ValueTypeNumber}, nil
}
```

```go
// core/cmd/del.go
func (c *Del) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    count := mem.RemoveMany(c.Base.Args)
    return &core.ValueWrapper{Value: count, ValueType: core.ValueTypeNumber}, nil
}
```

Both delegate to a single `Memory` method that holds the lock for the entire operation — one lock acquisition for N keys rather than N acquisitions. See Chapter 7 for why this matters.

---

## 6.6 LPUSH / RPUSH — List Operations

```go
// core/cmd/lpush.go
func (c *Lpush) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    key := c.Base.Args[0]
    newItems := c.Base.Args[1:]

    // Reverse so the last argument ends up at the front (Redis LPUSH semantics)
    reversed := make([]string, len(newItems))
    for i, v := range newItems {
        reversed[len(newItems)-1-i] = v
    }

    var newList []string
    if mem.Has(key) {
        vw := mem.Get(key)
        if vw.ValueType != core.ValueTypeList {
            return nil, core.NewWrongTypeError("Operation against a key holding the wrong kind of value")
        }
        existing := vw.Value.([]string)
        newList = append(reversed, existing...)
    } else {
        newList = reversed
    }

    mem.PutData(key, &core.ValueWrapper{Value: newList, ValueType: core.ValueTypeList})
    return &core.ValueWrapper{Value: len(newList), ValueType: core.ValueTypeNumber}, nil
}
```

### `append` and the spread operator

```go
newList = append(reversed, existing...)
```

`append(dst, src...)` appends all elements of `src` to `dst`. The `...` **unpacks** the slice into individual arguments. Without `...`, you would be trying to append a `[]string` to a `[]string`, which is a type error.

### Why `make([]string, len(newItems))` then index assignment vs `append`?

Both achieve the same result. The `make` + index approach is clearer for the reversal:

```go
reversed := make([]string, len(newItems))
for i, v := range newItems {
    reversed[len(newItems)-1-i] = v   // write in reverse order
}
```

An `append`-based reversal would require a loop with explicit prepend logic (`reversed = append([]string{v}, reversed...)`), which allocates on every iteration.

---

## 6.7 LRANGE — Slicing a List

```go
func (c *Lrange) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    ...
    list := vw.Value.([]string)
    start := c.startIdx
    end := c.endIdx

    // clamp to valid bounds
    if start > len(list) || start > end {
        start = 0
    }
    if end < start || end > len(list) {
        end = len(list) - 1
    }

    slice := list[start : end+1]
    ...
}
```

### Slice syntax

```go
list[start : end+1]   // elements from index start to end (inclusive)
list[2:]              // elements from index 2 to the end
list[:3]              // elements from start to index 2 (inclusive)
list[:]               // all elements (a slice of the whole)
```

The slice operator returns a `[]string` that shares the same underlying array as `list`. Modifying elements of the slice would modify `list` — but since we are returning a copy to the caller (via `ValueWrapper`), this is safe here.

### Bounds clamping instead of error

Redis `LRANGE` does not error on out-of-bounds indices — it clamps. `LRANGE key 0 99999` on a 3-element list returns all 3 elements. The clamping logic mirrors this behaviour.

---

## 6.8 FLUSHALL — Destructive Simplicity

```go
func (c *FlushAll) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
    mem.FullFlush()
    return &core.ValueWrapper{Value: "OK", ValueType: core.ValueTypeString}, nil
}
```

One line of logic. The complexity is entirely inside `Memory.FullFlush`, which replaces both maps with fresh empty maps under a write lock. Pure Go garbage collection handles the old maps.

---

## 6.9 Returning Lists to the Caller

Commands that return lists (`LRANGE`, `LPUSH` response format in some clients) return a `*ValueWrapper` with `ValueType == ValueTypeList`. The command handler then serializes it:

```go
// core/cmd/command_handler.go — LRANGE case
list := res.Value.([]string)
iArr := make([]interface{}, len(list))
for i, v := range list {
    iArr[i] = v
}
return s.SerializeArray(iArr), nil
```

The `[]string` is converted to `[]interface{}` before passing to `SerializeArray` because Go slices are not covariant. A `[]string` is not a `[]interface{}` even though `string` satisfies `interface{}`.

---

## 6.10 Testing All 12 Commands

`core/cmd/command_handler_test.go` has 36 tests covering every command including edge cases. Run them:

```bash
go test ./core/cmd/... -v
```

Key edge cases to look for in the tests:
- GET on a missing key → `$-1\r\n`
- INCR on a key holding a string → `-WRONGTYPE ...`  
- LPUSH multiple values → correct order in LRANGE
- SET with NX when key exists → `$-1\r\n` (nil response)
- SET with PX 100 then sleep and GET → `$-1\r\n` (expired)
- LRANGE with 0 and a large end index → returns all elements (clamped)

---

## Exercises

1. Implement `GETSET key newvalue` — returns the old value and sets the new one atomically. Use a single `Memory` lock to avoid a race between Get and Set.

2. The current `INCR` calls `mem.Get` and then `mem.PutData` as two separate lock operations. Describe the race condition this creates for concurrent `INCR` calls on the same key. How would you fix it?

3. `LPUSH key a b c` in Redis results in the list `[c, b, a]` — the arguments are pushed one at a time left-to-right, so the last one ends up at the front. Verify this is what the code produces by tracing the reversal logic for `newItems = ["a", "b", "c"]`.

4. Add a `LLEN key` command that returns the length of the list stored at `key`. Return `0` if the key does not exist, `WrongTypeError` if it holds a non-list.
