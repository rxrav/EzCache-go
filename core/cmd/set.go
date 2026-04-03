package cmd

import (
	"strconv"
	"strings"
	"time"

	"github.com/rxrav/ezcache-go/core"
)

const reallyBigTimeVal int64 = 100_000_000_000

type Set struct {
	Base       BaseCommand
	optNxXx    string // "NX", "XX", or "NONE"
	optExPx    string // "EX", "PX", or "NONE"
	optTimeVal int64
}

func (c *Set) Build(args []interface{}) Command {
	c.Base.Build(args)
	c.optNxXx = "NONE"
	c.optExPx = "NONE"
	c.optTimeVal = reallyBigTimeVal
	return c
}

func isNxXx(s string) bool {
	u := strings.ToUpper(s)
	return u == "NX" || u == "XX"
}

func isExPx(s string) (bool, error) {
	u := strings.ToUpper(s)
	if u == "EX" || u == "PX" {
		return true, nil
	}
	if u == "EXAT" || u == "PXAT" {
		return false, core.NewEzCacheError("EXAT & PXAT are not supported yet")
	}
	return false, nil
}

func isNumber(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil
}

func (c *Set) Validate() error {
	if !strings.EqualFold(c.Base.Cmd, "SET") {
		return core.NewValidationError("Not correct use of 'set' command!")
	}
	n := len(c.Base.Args)
	if n < 2 {
		return core.NewValidationError("Too few arguments, example: set name john [nx|xx] [ex|px] timeVal")
	}
	if n > 5 {
		return core.NewValidationError("Too many arguments, example: set name john [nx|xx] [ex|px] timeVal")
	}

	for i := 2; i < n; i++ {
		arg := c.Base.Args[i]
		exPxMatch, exPxErr := isExPx(arg)
		if exPxErr != nil {
			return exPxErr
		}
		if isNxXx(arg) {
			c.optNxXx = strings.ToUpper(arg)
		} else if exPxMatch {
			c.optExPx = strings.ToUpper(arg)
			// next token must be the time value
			if i+1 >= n {
				return core.NewValidationError("Hmm.. seems like a syntax error")
			}
			tv, err := strconv.ParseInt(c.Base.Args[i+1], 10, 64)
			if err != nil {
				return core.NewValidationError("Time value is not a number")
			}
			if tv <= 0 {
				return core.NewValidationError("Time is in past, can't use with " + strings.ToUpper(arg))
			}
			c.optTimeVal = tv
		} else if isNumber(arg) {
			// a number is only valid after EX/PX
			if i == 0 || !func() bool { ok, _ := isExPx(c.Base.Args[i-1]); return ok }() {
				return core.NewValidationError("Misplaced number value")
			}
		} else {
			return core.NewValidationError("Hmm.. seems like a syntax error")
		}
	}
	return nil
}

func (c *Set) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
	key := c.Base.Args[0]
	val := c.Base.Args[1]

	var timeoutMs int64
	switch c.optExPx {
	case "EX":
		timeoutMs = c.optTimeVal * 1000
	case "PX":
		timeoutMs = c.optTimeVal
	default:
		timeoutMs = reallyBigTimeVal
	}

	var vw *core.ValueWrapper
	if n, err := strconv.Atoi(val); err == nil {
		vw = &core.ValueWrapper{Value: n, ValueType: core.ValueTypeNumber}
	} else {
		vw = &core.ValueWrapper{Value: val, ValueType: core.ValueTypeString}
	}

	switch strings.ToUpper(c.optNxXx) {
	case "XX":
		if !mem.Has(key) {
			return nil, nil
		}
		if err := set(mem, key, vw, timeoutMs); err != nil {
			return nil, err
		}
	case "NX":
		if mem.Has(key) {
			return nil, nil
		}
		if err := set(mem, key, vw, timeoutMs); err != nil {
			return nil, err
		}
	default:
		if err := set(mem, key, vw, timeoutMs); err != nil {
			return nil, err
		}
	}
	return &core.ValueWrapper{Value: "OK", ValueType: core.ValueTypeString}, nil
}

func set(mem *core.Memory, key string, vw *core.ValueWrapper, timeoutMs int64) error {
	// Single write-lock: prevents window where key exists without expiry metadata.
	return mem.PutDataWithExpiry(key, vw, &core.ExpiryMetadata{
		SetAt:    time.Now().UnixMilli(),
		ValidFor: timeoutMs,
	})
}
