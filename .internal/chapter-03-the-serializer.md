# Chapter 3 — The Serializer: Writing RESP2

## Chapter Goal

The serializer's job is simple: take a Go value and produce the RESP2-encoded bytes that a Redis client expects to receive. This chapter builds `Resp2Serializer`, introduces string formatting and the `fmt` package, and teaches you to write tests first.

---

## 3.1 Write the Tests Before the Code

Open `core/serializer_test.go`. Read every test case before reading `serializer.go`. This is the correct order: the tests define what "correct" means, and the implementation exists solely to satisfy that definition. Every function in this chapter will be verified by a test you can run with:

```bash
go test ./core/... -v -run TestSerializ
```

---

## 3.2 The Serializer Struct

```go
// core/serializer.go
package core

type Resp2Serializer struct{}
```

An empty struct with no fields. It exists only to namespace the methods — a common Go pattern when you want a namespaced set of functions but have no state to carry.

Why not use package-level functions (`func SerializeString(...)`)? Either works. Using a struct enables dependency injection: you can pass a `*Resp2Serializer` parameter to `CommandHandler` and swap it in tests. The zero-field struct costs nothing — `&Resp2Serializer{}` allocates zero bytes.

---

## 3.3 Simple String (`+`)

```go
func (s *Resp2Serializer) SerializeString(str *string, isBulk bool) string {
    if isBulk {
        if str == nil {
            return string(BulkStr) + "-1" + CRLF
        }
        if *str == "" {
            return string(BulkStr) + "0" + CRLF
        }
        return fmt.Sprintf("%c%d%s%s%s", BulkStr, len(*str), CRLF, *str, CRLF)
    }
    if str == nil {
        return s.SerializeError(fmt.Errorf("cannot serialize nil as simple string"))
    }
    if strings.ContainsRune(*str, CR) || strings.ContainsRune(*str, LF) {
        return s.SerializeError(fmt.Errorf("this is a bulk str, can't serialize as simple str"))
    }
    return string(SimpleStr) + *str + CRLF
}
```

### Why a pointer parameter (`*string`) instead of `string`?

Because `nil` has meaning: a null bulk string (`$-1\r\n`) is the RESP2 encoding of "key not found". If we used a plain `string`, there would be no way to represent null — the empty string `""` is not the same as null. Using `*string` lets us pass `nil` to mean "absent" and `&someString` to mean "present".

### `fmt.Sprintf` format verbs

```go
fmt.Sprintf("%c%d%s%s%s", BulkStr, len(*str), CRLF, *str, CRLF)
```

| Verb | Meaning |
|------|---------|
| `%c` | Character (rune) |
| `%d` | Decimal integer |
| `%s` | String |
| `%v` | Default format for any type |
| `%q` | Quoted string (adds double quotes, escapes special chars) |
| `%w` | Wrap an error (only in `fmt.Errorf`) |

For the bulk string `"hello"` this produces: `$5\r\nhello\r\n` — the `$` character, length `5`, CRLF, the value, CRLF.

### String concatenation

For simple cases `+` is fine:

```go
return string(SimpleStr) + *str + CRLF   // "+OK\r\n"
```

`string(SimpleStr)` converts the `rune` constant `'+'` to the single-character string `"+"`. In Go, a `rune` and a `string` of one character are different types — the conversion is explicit.

For building strings in a loop, use `strings.Builder` (Chapter 4).

---

## 3.4 Error (`-`)

```go
func (s *Resp2Serializer) SerializeError(err error) string {
    return string(SimpleErr) + err.Error() + CRLF
}
```

The parameter type is `error` — the built-in interface. Any type with an `Error() string` method satisfies it. The serializer does not care what kind of error it receives; it calls `Error()` to get the message string and wraps it in RESP2 format.

Examples:
- `SerializeError(fmt.Errorf("unknown command"))` → `-unknown command\r\n`
- `SerializeError(core.NewValidationError("bad args"))` → `-VALERR bad args\r\n`

---

## 3.5 Integer (`:`)

```go
func (s *Resp2Serializer) SerializeInt(n int) string {
    return fmt.Sprintf("%c%d%s", Integer, n, CRLF)
}
```

`SerializeInt(42)` → `:42\r\n`
`SerializeInt(0)` → `:0\r\n`
`SerializeInt(-1)` → `:-1\r\n`

Used by `DEL` (number of deleted keys), `EXISTS` (number of found keys), `INCR`/`DECR` (new value), `LPUSH`/`RPUSH` (new list length).

---

## 3.6 Array (`*`)

```go
func (s *Resp2Serializer) SerializeArray(arr []interface{}) string {
    if arr == nil {
        return string(Array) + "-1" + CRLF
    }
    if len(arr) == 0 {
        return string(Array) + "0" + CRLF
    }
    var sb strings.Builder
    sb.WriteString(fmt.Sprintf("%c%d%s", Array, len(arr), CRLF))
    for _, item := range arr {
        switch v := item.(type) {
        case string:
            sb.WriteString(s.SerializeString(&v, true))
        case int:
            sb.WriteString(s.SerializeInt(v))
        }
    }
    return sb.String()
}
```

### `strings.Builder`

`strings.Builder` is the right tool when concatenating strings in a loop. The naive approach — `result += newString` in a loop — allocates a new string on every iteration. `strings.Builder` maintains an internal byte slice that grows geometrically:

```go
var sb strings.Builder
sb.WriteString("*3\r\n")
sb.WriteString("$3\r\n")
sb.WriteString("SET\r\n")
result := sb.String()   // single allocation here
```

### Type switch in `SerializeArray`

```go
switch v := item.(type) {
case string:
    // v is typed as string here
case int:
    // v is typed as int here
}
```

The `v := item.(type)` form is a **type switch** — it tests the runtime type of `item` and assigns the concretely-typed value to `v` within each case branch. Without it, you would need a type assertion for each case.

### Null array vs empty array

- `nil` slice → `*-1\r\n` (null array — "key not found" for list operations)
- Empty slice → `*0\r\n` (empty array — list exists but is empty)
- The distinction matters for clients that check `nil` vs empty in their response handling.

---

## 3.7 String Array Helper

```go
func (s *Resp2Serializer) SerializeStringArray(arr []string) string {
    if arr == nil {
        return string(Array) + "-1" + CRLF
    }
    iArr := make([]interface{}, len(arr))
    for i, v := range arr {
        iArr[i] = v
    }
    return s.SerializeArray(iArr)
}
```

`LRANGE` returns a `[]string`. This helper converts it to `[]interface{}` and delegates to `SerializeArray`. The conversion is necessary because Go slices are not covariant: `[]string` is not assignable to `[]interface{}` even though every `string` satisfies `interface{}`.

---

## 3.8 Testing Serialization

The serializer tests are pure unit tests: no network, no server, no state. Each test builds a `Resp2Serializer`, calls a serialization method, and asserts the result with a string comparison.

The standard testing function signature:

```go
func TestSerializeString(t *testing.T) {
    s := &core.Resp2Serializer{}
    v := "OK"
    got := s.SerializeString(&v, false)
    want := "+OK\r\n"
    if got != want {
        t.Errorf("got %q, want %q", got, want)
    }
}
```

`t.Errorf` marks the test as failed but continues running. `t.Fatalf` marks it failed and stops the current test function. Use `Fatalf` when subsequent assertions would be meaningless if the first one fails.

### Table-driven tests

When you have many similar cases, a table avoids repeating the test structure:

```go
func TestSerializeInt(t *testing.T) {
    s := &core.Resp2Serializer{}
    cases := []struct {
        input int
        want  string
    }{
        {0, ":0\r\n"},
        {42, ":42\r\n"},
        {-1, ":-1\r\n"},
    }
    for _, tc := range cases {
        got := s.SerializeInt(tc.input)
        if got != tc.want {
            t.Errorf("SerializeInt(%d) = %q, want %q", tc.input, got, tc.want)
        }
    }
}
```

The anonymous struct (`struct{ input int; want string }`) inline as a slice literal is the canonical Go table-driven test pattern.

---

## 3.9 Running the Tests

```bash
# Run all tests in the core package with verbose output
go test ./core/... -v

# Run only tests whose names match a pattern
go test ./core/... -v -run TestSerialize

# Run with the race detector (always do this during development)
go test ./core/... -race
```

All serializer tests should pass. If any fail, read the output: `got` shows what your code produced, `want` shows what was expected. The `%q` verb in `t.Errorf` is key — it wraps the string in double quotes and escapes `\r` and `\n` as `\r` and `\n`, making invisible whitespace visible.

---

## Exercises

1. Add a `SerializeBulkString(s string) string` method that always produces a bulk string. It should be equivalent to `SerializeString(&s, true)`. Add tests for it.

2. What does `SerializeString(nil, false)` return? Is that the right behaviour? Read the code and the test. What is the RESP2 contract for a "nil simple string"?

3. Manually compute what `SerializeArray([]interface{}{"GET", "mykey"})` should return, character by character including `\r\n`. Then run the code. Do they match?

4. The `%q` format verb can be useful for debugging invisible characters. Write a small main program that prints `fmt.Printf("%q\n", "+OK\r\n")`. Explain the output.
