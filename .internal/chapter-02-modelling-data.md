# Chapter 2 — Modelling Data in Go

## Chapter Goal

Before we touch the network or the protocol, we need to answer: *what do we store, and in what shape?*

Redis stores strings, integers, and lists under string keys. Each key can optionally have a time-to-live. This chapter builds the data model that everything else depends on.

---

## 2.1 Constants

The first file to read in any Go project is usually the constants file. Constants are named compile-time values that never change.

```go
// core/constants.go
package core

const (
    CR   = '\r'
    LF   = '\n'
    CRLF = "\r\n"

    SimpleStr = '+'
    SimpleErr = '-'
    Integer   = ':'
    BulkStr   = '$'
    Array     = '*'

    Separator             = "\n__SEP__\n"
    DatFileNameAtCurrPath = "./ezcache.backup"

    MaxBufferSize = 4096
)
```

A few things to notice:
- Single-character constants use **rune literals** (`'\r'`). A `rune` is Go's alias for `int32`, representing a Unicode code point.
- String constants use **double quotes** (`"\r\n"`).
- `MaxBufferSize = 4096` is the TCP read buffer size. Any single command must fit in 4 KB — a deliberate simplification (real Redis uses a resizable ring buffer).
- `Separator = "\n__SEP__\n"` is the delimiter between the two JSON blobs in the backup file. An arbitrary string unlikely to appear in real data.

### When to use `const` vs `var`

- Use `const` for values that are truly fixed at compile time: protocol bytes, file names, buffer sizes.
- Use `var` for values that are initialised once at startup but might change.
- Use function-local variables for everything else.

---

## 2.2 Enumerations with `iota`

Go has no `enum` keyword. The idiomatic pattern is a named integer type combined with `iota`:

```go
// core/value_type.go
package core

type ValueType int

const (
    ValueTypeString ValueType = iota  // = 0
    ValueTypeNumber                   // = 1  (iota auto-increments)
    ValueTypeList                     // = 2
)
```

`iota` resets to `0` at the start of each `const` block and increments by 1 per line. The result is a sequence of named integer constants.

The named type `ValueType` (distinct from plain `int`) gives type safety. The compiler will reject `var vt ValueType = 99` if `99` is an untyped value not assignable to `ValueType` through explicit assignment — and more importantly, it prevents accidentally passing a raw `int` where a `ValueType` is expected.

### Adding a `String()` method

We give `ValueType` a `String()` method so it prints as `"STRING"` rather than `"0"` in logs and JSON:

```go
func (v ValueType) String() string {
    switch v {
    case ValueTypeString:
        return "STRING"
    case ValueTypeNumber:
        return "NUMBER"
    case ValueTypeList:
        return "LIST"
    default:
        return "UNKNOWN"
    }
}
```

This satisfies the `fmt.Stringer` interface (the standard library calls `String()` automatically when formatting with `%v` or `%s`). This method uses a **value receiver** (`v ValueType`, not `*ValueType`) because:
1. `ValueType` is just an `int` — copying it is free.
2. The method does not modify the receiver.

---

## 2.3 Structs

A struct groups related fields under one name.

```go
// core/expiry_metadata.go
package core

type ExpiryMetadata struct {
    SetAt    int64 `json:"setAt"`
    ValidFor int64 `json:"validFor"`
}
```

`SetAt` is the Unix timestamp (milliseconds) when the key was stored. `ValidFor` is the TTL in milliseconds. To check if a key has expired:

```go
time.Now().UnixMilli() - em.SetAt > em.ValidFor
```

The backtick annotations are **struct tags**. They are metadata for external packages — here, `encoding/json` uses them to choose the JSON field names (`setAt` and `validFor` instead of `SetAt` and `ValidFor`). Without tags, JSON uses the Go field name verbatim.

### Struct instantiation and the `&` operator

```go
em := &ExpiryMetadata{
    SetAt:    time.Now().UnixMilli(),
    ValidFor: timeoutMs,
}
```

`&ExpiryMetadata{...}` allocates a `ExpiryMetadata` on the heap and returns a **pointer** to it (`*ExpiryMetadata`). We almost always work with pointers to structs because:
- Passing `*ExpiryMetadata` is one 8-byte pointer, not a copy of the whole struct.
- Pointer receivers allow methods to mutate the struct.

---

## 2.4 The `any` Type and Dynamic Values

Redis stores three types of values under the same key namespace. In Go we need one type that can hold all three. Enter `any` (the alias for `interface{}`):

```go
// core/value_wrapper.go
type ValueWrapper struct {
    Value     any        // string, int, or []string at runtime
    ValueType ValueType  // the discriminator tag
}
```

`any` accepts a value of *any* type. The trade-off: the compiler cannot tell you at compile time what concrete type `Value` holds. That responsibility falls to the programmer — we must check `ValueType` before using `Value`.

### Why not use separate struct types?

We *could* have `StringValue`, `NumberValue`, `ListValue`. Then every command function would need to accept one of three types. The dispatch code becomes a union of switch cases with no shared path. The single `ValueWrapper` type with a discriminator field keeps the command interface (`Execute(mem *Memory) (*ValueWrapper, error)`) uniform and simple.

### Type assertions

To extract the concrete value from `any`, use a **type assertion**:

```go
// Safe — panics if ValueWrapper.Value is not a string
s := vw.Value.(string)

// Checked — ok is false instead of panic
s, ok := vw.Value.(string)
if !ok {
    // handle unexpected type
}
```

In `Get.Execute`:

```go
switch obj.ValueType {
case core.ValueTypeString:
    return &core.ValueWrapper{Value: obj.Value.(string), ...}, nil
case core.ValueTypeNumber:
    return &core.ValueWrapper{Value: obj.Value.(int), ...}, nil
default:
    return nil, core.NewWrongTypeError("...")
}
```

We always check `ValueType` before asserting — this is the discipline that keeps the codebase safe.

---

## 2.5 Custom JSON Marshaling

`encoding/json` works automatically for most types, but `interface{}` / `any` does not round-trip cleanly. When JSON decodes a number into `interface{}`, it produces a `float64`, not an `int`. After a save-and-restore cycle, `vw.Value.(int)` would panic.

The fix: implement the `json.Marshaler` and `json.Unmarshaler` interfaces on `ValueWrapper`.

An interface is satisfied **implicitly** in Go — no declaration needed. If a type has the right methods, it satisfies the interface:

```go
// json.Marshaler interface (from encoding/json):
// type Marshaler interface { MarshalJSON() ([]byte, error) }

func (v ValueWrapper) MarshalJSON() ([]byte, error) {
    raw, err := json.Marshal(v.Value)
    if err != nil {
        return nil, err
    }
    return json.Marshal(valueWrapperJSON{
        Value:     raw,        // json.RawMessage — raw bytes, not re-encoded
        ValueType: v.ValueType.String(),
    })
}
```

`json.RawMessage` is `[]byte` underneath. It stores already-encoded JSON so the outer marshal does not double-encode it.

For unmarshaling, we read `ValueType` first, then decode `Value` into the correct Go type:

```go
func (v *ValueWrapper) UnmarshalJSON(data []byte) error {
    var j valueWrapperJSON
    if err := json.Unmarshal(data, &j); err != nil {
        return err
    }
    switch j.ValueType {
    case "STRING":
        var s string
        if err := json.Unmarshal(j.Value, &s); err != nil {
            return err
        }
        v.ValueType = ValueTypeString
        v.Value = s
    case "NUMBER":
        var n int
        if err := json.Unmarshal(j.Value, &n); err != nil {
            return err
        }
        v.ValueType = ValueTypeNumber
        v.Value = n
    case "LIST":
        var l []string
        if err := json.Unmarshal(j.Value, &l); err != nil {
            return err
        }
        v.ValueType = ValueTypeList
        v.Value = l
    default:
        return fmt.Errorf("unknown value type: %s", j.ValueType)
    }
    return nil
}
```

This is the **type switch** pattern — switching on a string discriminator to recover the original concrete type. The result is a perfectly round-tripping `ValueWrapper` through JSON.

---

## 2.6 Pointers — The Essentials

Three operators to know:

| Syntax | Meaning |
|--------|---------|
| `*T` | The type "pointer to T" |
| `&x` | Take the address of `x` — result is `*T` |
| `*p` | Dereference pointer `p` — result is `T` |

```go
vw := &ValueWrapper{Value: "hello", ValueType: ValueTypeString}
// vw is *ValueWrapper

fmt.Println(vw.Value)   // Go auto-dereferences: equivalent to (*vw).Value
```

A pointer's zero value is `nil`. Dereferencing `nil` panics immediately. This is a deliberate design: it is better to crash loudly with a clear location than to produce silent wrong answers. Always nil-check before dereferencing:

```go
obj, expMd := mem.GetWithExpiry(key)
if obj == nil {
    return nil, nil  // key does not exist
}
// safe to use obj here
```

### Pointer vs value semantics in maps

```go
mainMemory map[string]*ValueWrapper   // map of pointers
```

Storing `*ValueWrapper` in the map (not `ValueWrapper`) means:
- Multiple keys could point to the same `ValueWrapper` if we wanted (we don't, but it is possible).
- There is no hidden copy of the struct on every map write.
- `nil` is a valid map value and serves as "key present but value is nil" — though we don't use that here.

---

## 2.7 Zero Values and Why They Matter

Every Go variable has a zero value — the default when nothing is assigned:

```go
var em *ExpiryMetadata   // nil
var count int            // 0
var name string          // ""
var list []string        // nil (not allocated, safe to append to)
var m map[string]int     // nil (NOT safe to write to — must make first)
```

The project exploits zero values intentionally. A key with no TTL simply has no entry in the `expiryMetadata` map — `mem.GetExpMd(key)` returns `nil`, and the expiry check `expMd != nil && hasExpired(expMd)` short-circuits to `false`. No sentinel value, no special "infinity" TTL constant.

---

## 2.8 The Memory Structure (Preview)

The complete in-memory store is two maps under a shared mutex:

```go
type Memory struct {
    mu             sync.RWMutex
    mainMemory     map[string]*ValueWrapper
    expiryMetadata map[string]*ExpiryMetadata
}
```

We cover `sync.RWMutex` fully in Chapter 7. For now, understand the shape: two separate maps, both keyed by `string`. Every key in `expiryMetadata` corresponds to a key in `mainMemory` that has an active TTL. Keys without a TTL exist only in `mainMemory`.

---

## Exercises

1. Add a fourth value type `ValueTypeFloat` with value `3` to `value_type.go`. Add its `String()` case. Does the existing code compile? What needs updating?

2. Create a `ValueWrapper` holding the integer `42` and marshal it to JSON. Print the JSON. Then unmarshal it back into a new `ValueWrapper`. Confirm `vw.Value.(int) == 42`. Write this as a Go test.

3. What would happen if `ValueWrapper.Value` were typed as `interface{ String() string }` instead of `any`? Which of the three value types would stop working?

4. Write the `ExpiryMetadata` for a key set now with a 10-second TTL. Write the `hasExpired` check from `get.go` by hand. At what Unix millisecond does the key expire?
