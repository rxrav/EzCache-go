# Chapter 4 — The Deserializer: Parsing RESP2

## Chapter Goal

The deserializer is the mirror of the serializer: raw bytes arrive from the network, and we must parse them into usable Go values. This chapter covers string parsing, `strconv`, `strings.Split`, and the boundary between what EzCache handles and what a production parser would need to do differently.

---

## 4.1 What Arrives on the Wire

Every command from a real Redis client arrives as a RESP2 array. The client encodes `SET mykey hello` as:

```
*3\r\n$3\r\nSET\r\n$5\r\nmykey\r\n$5\r\nhello\r\n
```

Our deserializer must:
1. Confirm the first byte is `*` (array).
2. Read the count (`3`).
3. For each element, confirm it is `$` (bulk string), read its length, read that many bytes.
4. Return `[]interface{}{"SET", "mykey", "hello"}`.

---

## 4.2 The Deserializer Struct

```go
// core/deserializer.go
type Resp2Deserializer struct{}
```

Same pattern as the serializer — an empty struct for method namespacing. Zero allocation cost.

---

## 4.3 Parsing Simple Strings and Bulk Strings

```go
func (d *Resp2Deserializer) DeserializeString(msg string) (*string, error) {
    if len(msg) == 0 {
        return nil, fmt.Errorf("empty message")
    }
    switch msg[0] {
    case SimpleStr:
        s := d.parseSimpleString(msg)
        return &s, nil
    case BulkStr:
        return d.parseBulkString(msg)
    default:
        return nil, fmt.Errorf("unexpected type byte: %c", msg[0])
    }
}
```

### Indexing into a string

In Go, `msg[0]` returns a `byte` (an alias for `uint8`), not a `rune`. For ASCII — which RESP2 is — this is fine. All RESP2 type bytes (`+`, `-`, `:`, `$`, `*`) are single-byte ASCII characters.

### The switch on `msg[0]`

This is a **type dispatch on the first byte**, not a type switch in the Go sense. We read the protocol discriminator and call the appropriate parser. Every RESP2 parser starts this way.

### `parseBulkString`

```go
func (d *Resp2Deserializer) parseBulkString(msg string) (*string, error) {
    // format: "$6\r\nfoobar\r\n" or "$-1\r\n" for null
    parts := strings.SplitN(msg, CRLF, 3)
    // parts[0] = "$6", parts[1] = "foobar", parts[2] = "" (or trailing)
    lenStr := parts[0][1:]   // strip the leading '$'
    length, err := strconv.Atoi(lenStr)
    if err != nil {
        return nil, fmt.Errorf("malformed bulk string length: %w", err)
    }
    if length == -1 {
        return nil, nil   // null bulk string
    }
    if len(parts) < 2 {
        return nil, fmt.Errorf("malformed bulk string")
    }
    s := parts[1]
    return &s, nil
}
```

### `strings.SplitN`

```go
strings.SplitN(s, sep, n)
```

Splits `s` at each occurrence of `sep`, returning at most `n` parts. The last part contains everything remaining (unsplit). This is safer than `strings.Split` when you know how many sections you expect and want to avoid processing the tail:

```go
strings.SplitN("$6\r\nfoobar\r\n", "\r\n", 3)
// → ["$6", "foobar", ""]
```

### `strconv.Atoi`

Converts a decimal string to `int`:

```go
n, err := strconv.Atoi("42")   // n = 42, err = nil
n, err := strconv.Atoi("abc")  // n = 0,  err = non-nil
```

Always check the error. An invalid length field in a RESP2 message should be reported to the client, not cause a panic.

### Returning `*string` (nullable)

`parseBulkString` returns `(*string, error)` where `nil` represents the RESP2 null bulk string (`$-1\r\n`). This maps Redis's "no value" directly to Go's nil pointer, without a magic sentinel string.

---

## 4.4 Parsing Integers

```go
func (d *Resp2Deserializer) DeserializeInteger(msg string) (int, error) {
    if len(msg) == 0 || msg[0] != Integer {
        return 0, fmt.Errorf("unexpected type byte")
    }
    return d.parseInteger(msg)
}

func (d *Resp2Deserializer) parseInteger(msg string) (int, error) {
    // format: ":99\r\n"
    end := strings.LastIndex(msg, CRLF)
    if end < 0 {
        return 0, fmt.Errorf("malformed integer")
    }
    return strconv.Atoi(msg[1:end])
}
```

`msg[1:end]` is a **string slice** — it produces a new string containing the bytes from index 1 up to (but not including) `end`. For `":99\r\n"`, `end` is 3, so `msg[1:3]` = `"99"`.

### `strings.LastIndex` vs `strings.Index`

We use `LastIndex` to find the `\r\n` at the very end of the integer message. For a well-formed integer this does not matter, but it is defensive: if the input somehow arrives with multiple `\r\n` sequences, `LastIndex` still picks the correct terminal one.

---

## 4.5 The Array Parser — The Most Important Function

All commands arrive as arrays. `parseArray` is the core of the deserializer:

```go
func (d *Resp2Deserializer) parseArray(msg string) ([]interface{}, error) {
    tokens := strings.Split(msg, CRLF)
    // tokens[0] = "*3", tokens[1] = "$3", tokens[2] = "SET",
    // tokens[3] = "$5", tokens[4] = "mykey", tokens[5] = "$5",
    // tokens[6] = "hello", tokens[7] = ""

    arrSizeStr := tokens[0][1:]    // strip leading '*'
    arrSize, err := strconv.Atoi(arrSizeStr)
    if err != nil {
        return nil, fmt.Errorf("malformed array size: %w", err)
    }
    if arrSize == -1 {
        return nil, nil            // null array
    }
    if arrSize == 0 {
        return []interface{}{}, nil
    }

    items := make([]interface{}, arrSize)
    i := 1
    for j := 0; j < arrSize; j++ {
        if i >= len(tokens) {
            return nil, fmt.Errorf("array too short")
        }
        typeByte := tokens[i][0]
        switch typeByte {
        case BulkStr:
            i++   // skip past the "$N" token
            if i >= len(tokens) {
                return nil, fmt.Errorf("missing bulk string data")
            }
            items[j] = tokens[i]
        // ...other types
        }
        i++
    }
    return items, nil
}
```

### `make` for slices

```go
items := make([]interface{}, arrSize)
```

`make([]T, length)` allocates a slice with `length` elements, all zero-valued. The slice is pre-sized — no reallocations happen when we assign `items[j] = ...`.

Compare to:
- `var items []interface{}` — nil slice, needs `append` (causes reallocations)
- `items := []interface{}{}` — empty slice, also needs `append`

When you know the final size upfront, `make` with the exact size is always correct.

### Splitting on `CRLF`

The entire command is split on `\r\n`. This works because RESP2 uses `\r\n` as the exclusive separator and the bulk string length tells us how many bytes of data follow — we skip the `$N` header token and take the data token directly.

**Important limitation**: this assumes the data itself contains no `\r\n`. That is true for our test data but false in general — a binary value could contain `\r\n`. A production parser reads byte counts exactly rather than splitting on separators.

---

## 4.6 Error Wrapping with `%w`

```go
return nil, fmt.Errorf("malformed array size: %w", err)
```

`%w` wraps the original error inside a new error. The new error message contains both messages when printed, and callers can unwrap it using `errors.As` or `errors.Is` to recover the original error type:

```go
n, err := strconv.Atoi(s)
if err != nil {
    wrapped := fmt.Errorf("parsing array size: %w", err)
    // wrapped.Error() → "parsing array size: strconv.Atoi: parsing \"abc\": invalid syntax"
    
    var numErr *strconv.NumError
    errors.As(wrapped, &numErr)  // true — unwraps through the chain
}
```

Wrapping adds context ("where did this fail?") without throwing away the original error's type information.

---

## 4.7 What This Deserializer Does Not Handle

Understanding the limitations is as important as understanding the implementation:

| Limitation | Practical Impact | Production Fix |
|-----------|-----------------|----------------|
| Full command must arrive in one `Read()` call | Works fine at low throughput; breaks with large values or heavy pipelining | Ring buffer + incremental frame parser |
| `strings.Split` on `\r\n` breaks for binary values | Fine for ASCII keys/values; wrong for arbitrary bytes | Parse byte counts exactly, use `io.ReadFull` |
| No inline command support | `redis-cli` sometimes sends inline `PING\r\n`, not RESP2 | Check first byte: `*` vs non-`*` |

These limitations are explicitly acceptable for a learning project. Knowing what they are is what separates a junior engineer from a senior one.

---

## 4.8 Testing the Deserializer

`core/deserializer_test.go` contains 13 tests. Each test constructs a raw RESP2 string and asserts the deserialized output. The structure mirrors the serializer tests:

```go
func TestDeserializeInteger(t *testing.T) {
    d := &core.Resp2Deserializer{}
    got, err := d.DeserializeInteger(":42\r\n")
    if err != nil {
        t.Fatal(err)
    }
    if got != 42 {
        t.Errorf("got %d, want 42", got)
    }
}
```

### Round-trip test idea

The serializer and deserializer should be inverses of each other. A round-trip test verifies this:

```go
func TestRoundTrip_Integer(t *testing.T) {
    s := &core.Resp2Serializer{}
    d := &core.Resp2Deserializer{}

    encoded := s.SerializeInt(99)
    decoded, err := d.DeserializeInteger(encoded)
    if err != nil || decoded != 99 {
        t.Errorf("round-trip failed: encoded=%q, decoded=%d, err=%v", encoded, decoded, err)
    }
}
```

Write round-trip tests for every type. They catch asymmetry bugs that single-direction tests miss.

---

## Exercises

1. Manually encode the command `LRANGE mylist 0 -1` as a RESP2 array string. Feed it to `DeserializeArray`. Print each element of the returned slice. Verify the output.

2. What does `DeserializeArray("*0\r\n")` return? What does `DeserializeArray("*-1\r\n")` return? Write tests for both.

3. The `parseArray` function uses `strings.Split(msg, CRLF)` to tokenise the message. What happens if a bulk string *value* contains the literal characters `\r\n`? Write a test that exposes this and explain what you would need to change to handle it correctly.

4. Write a `DeserializeError` test that verifies the error message is extracted correctly from `-ERR some message\r\n`.
