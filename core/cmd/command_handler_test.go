package cmd_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/rxrav/ezcache-go/core"
	"github.com/rxrav/ezcache-go/core/cmd"
)

func newHandler() *cmd.CommandHandler {
	return cmd.NewCommandHandler(core.NewMemory())
}

func respArrayI(parts ...string) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("*%d\r\n", len(parts)))
	for _, p := range parts {
		sb.WriteString(fmt.Sprintf("$%d\r\n%s\r\n", len(p), p))
	}
	return sb.String()
}

func TestHandlerPing(t *testing.T) {
	h := newHandler()
	resp, disc := h.HandleCommand(respArrayI("ping"))
	if disc {
		t.Fatal("unexpected disconnect")
	}
	if resp != "+PONG\r\n" {
		t.Errorf("expected '+PONG\\r\\n', got %q", resp)
	}
}

func TestHandlerEcho(t *testing.T) {
	h := newHandler()
	resp, disc := h.HandleCommand(respArrayI("echo", "hello world"))
	if disc {
		t.Fatal("unexpected disconnect")
	}
	d := &core.Resp2Deserializer{}
	result, err := d.DeserializeString(resp)
	if err != nil || result == nil || *result != "hello world" {
		t.Errorf("expected 'hello world', got resp=%q err=%v", resp, err)
	}
}

func TestHandlerSet(t *testing.T) {
	h := newHandler()
	resp, _ := h.HandleCommand(respArrayI("set", "name", "john"))
	if resp != "+OK\r\n" {
		t.Errorf("expected '+OK\\r\\n', got %q", resp)
	}
}

func TestHandlerGet(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("set", "name", "jane"))
	resp, _ := h.HandleCommand(respArrayI("get", "name"))
	d := &core.Resp2Deserializer{}
	result, err := d.DeserializeString(resp)
	if err != nil || result == nil || *result != "jane" {
		t.Errorf("expected 'jane', got resp=%q err=%v", resp, err)
	}
}

func TestHandlerGetNonExistentKey(t *testing.T) {
	h := newHandler()
	resp, _ := h.HandleCommand(respArrayI("get", "nonexistent"))
	if resp != "$-1\r\n" {
		t.Errorf("expected null bulk string, got %q", resp)
	}
}

func TestHandlerSetNxWhenKeyNotPresent(t *testing.T) {
	h := newHandler()
	resp, _ := h.HandleCommand(respArrayI("set", "nxkey", "val", "nx"))
	if resp != "+OK\r\n" {
		t.Errorf("expected '+OK\\r\\n', got %q", resp)
	}
}

func TestHandlerSetNxWhenKeyPresent(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("set", "nxkey2", "val"))
	resp, _ := h.HandleCommand(respArrayI("set", "nxkey2", "val2", "nx"))
	if resp != "$-1\r\n" {
		t.Errorf("expected null response for NX on existing key, got %q", resp)
	}
}

func TestHandlerSetXxWhenKeyPresent(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("set", "xxkey", "val"))
	resp, _ := h.HandleCommand(respArrayI("set", "xxkey", "val2", "xx"))
	if resp != "+OK\r\n" {
		t.Errorf("expected '+OK\\r\\n', got %q", resp)
	}
}

func TestHandlerSetXxWhenKeyNotPresent(t *testing.T) {
	h := newHandler()
	resp, _ := h.HandleCommand(respArrayI("set", "xxkey2", "val", "xx"))
	if resp != "$-1\r\n" {
		t.Errorf("expected null response for XX on missing key, got %q", resp)
	}
}

func TestHandlerSetNegativeExTime(t *testing.T) {
	h := newHandler()
	resp, _ := h.HandleCommand(respArrayI("set", "expkey", "val", "ex", "-4"))
	if !strings.HasPrefix(resp, "-VALERR Time is in past") {
		t.Errorf("expected VALERR, got %q", resp)
	}
}

func TestHandlerSetNegativePxTime(t *testing.T) {
	h := newHandler()
	resp, _ := h.HandleCommand(respArrayI("set", "expkey", "val", "px", "-4"))
	if !strings.HasPrefix(resp, "-VALERR Time is in past") {
		t.Errorf("expected VALERR, got %q", resp)
	}
}

func TestHandlerSetBadOpt(t *testing.T) {
	h := newHandler()
	resp, _ := h.HandleCommand(respArrayI("set", "x", "10", "qx"))
	if !strings.HasPrefix(resp, "-VALERR Hmm.. seems like a syntax error") {
		t.Errorf("expected syntax error VALERR, got %q", resp)
	}
}

func TestHandlerSetBadExpTime(t *testing.T) {
	h := newHandler()
	resp, _ := h.HandleCommand(respArrayI("set", "x", "10", "ex", "I00"))
	if !strings.HasPrefix(resp, "-VALERR Time value is not a number") {
		t.Errorf("expected time value error, got %q", resp)
	}
}

func TestHandlerSetMisplacedNumber(t *testing.T) {
	h := newHandler()
	resp, _ := h.HandleCommand(respArrayI("set", "x", "10", "xx", "100"))
	if !strings.HasPrefix(resp, "-VALERR Misplaced number value") {
		t.Errorf("expected misplaced number error, got %q", resp)
	}
}

func TestHandlerExists(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("set", "name1", "john"))
	h.HandleCommand(respArrayI("set", "name2", "jim"))
	resp, _ := h.HandleCommand(respArrayI("exists", "name1", "name2"))
	d := &core.Resp2Deserializer{}
	n, err := d.DeserializeInteger(resp)
	if err != nil || n != 2 {
		t.Errorf("expected 2, got resp=%q err=%v", resp, err)
	}
}

func TestHandlerExistsMultipleTimes(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("set", "name1", "john"))
	h.HandleCommand(respArrayI("set", "name2", "jim"))
	resp, _ := h.HandleCommand(respArrayI("exists", "name1", "name1", "name2", "name10"))
	d := &core.Resp2Deserializer{}
	n, err := d.DeserializeInteger(resp)
	if err != nil || n != 3 {
		t.Errorf("expected 3, got resp=%q err=%v", resp, err)
	}
}

func TestHandlerExistsNonExistent(t *testing.T) {
	h := newHandler()
	resp, _ := h.HandleCommand(respArrayI("exists", "ghost"))
	d := &core.Resp2Deserializer{}
	n, err := d.DeserializeInteger(resp)
	if err != nil || n != 0 {
		t.Errorf("expected 0, got resp=%q err=%v", resp, err)
	}
}

func TestHandlerDelOne(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("set", "name-del", "john"))
	resp, _ := h.HandleCommand(respArrayI("del", "name-del"))
	d := &core.Resp2Deserializer{}
	n, err := d.DeserializeInteger(resp)
	if err != nil || n != 1 {
		t.Errorf("expected 1, got resp=%q err=%v", resp, err)
	}
}

func TestHandlerDelMultiple(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("set", "d1", "a"))
	h.HandleCommand(respArrayI("set", "d2", "b"))
	h.HandleCommand(respArrayI("set", "d3", "c"))
	resp, _ := h.HandleCommand(respArrayI("del", "d1", "d2", "d3"))
	d := &core.Resp2Deserializer{}
	n, err := d.DeserializeInteger(resp)
	if err != nil || n != 3 {
		t.Errorf("expected 3, got resp=%q err=%v", resp, err)
	}
}

func TestHandlerIncrByOne(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("set", "incr1", "1"))
	resp, _ := h.HandleCommand(respArrayI("incr", "incr1"))
	d := &core.Resp2Deserializer{}
	n, err := d.DeserializeInteger(resp)
	if err != nil || n != 2 {
		t.Errorf("expected 2, got resp=%q err=%v", resp, err)
	}
}

func TestHandlerIncrFromZero(t *testing.T) {
	h := newHandler()
	resp, _ := h.HandleCommand(respArrayI("incr", "incr-none"))
	d := &core.Resp2Deserializer{}
	n, err := d.DeserializeInteger(resp)
	if err != nil || n != 1 {
		t.Errorf("expected 1, got resp=%q err=%v", resp, err)
	}
}

func TestHandlerIncrWrongType(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("set", "incr-ex", "1b"))
	resp, _ := h.HandleCommand(respArrayI("incr", "incr-ex"))
	if !strings.HasPrefix(resp, "-WRONGTYPE Not a valid number type") {
		t.Errorf("expected WRONGTYPE, got %q", resp)
	}
}

func TestHandlerDecrByOne(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("set", "decr1", "2"))
	resp, _ := h.HandleCommand(respArrayI("decr", "decr1"))
	d := &core.Resp2Deserializer{}
	n, err := d.DeserializeInteger(resp)
	if err != nil || n != 1 {
		t.Errorf("expected 1, got resp=%q err=%v", resp, err)
	}
}

func TestHandlerDecrFromZero(t *testing.T) {
	h := newHandler()
	resp, _ := h.HandleCommand(respArrayI("decr", "decr-none"))
	d := &core.Resp2Deserializer{}
	n, err := d.DeserializeInteger(resp)
	if err != nil || n != -1 {
		t.Errorf("expected -1, got resp=%q err=%v", resp, err)
	}
}

func TestHandlerDecrWrongType(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("set", "decr-ex", "1b"))
	resp, _ := h.HandleCommand(respArrayI("decr", "decr-ex"))
	if !strings.HasPrefix(resp, "-WRONGTYPE Not a valid number type") {
		t.Errorf("expected WRONGTYPE, got %q", resp)
	}
}

func TestHandlerLpush(t *testing.T) {
	h := newHandler()
	resp, _ := h.HandleCommand(respArrayI("lpush", "lpushok", "1", "2", "3"))
	d := &core.Resp2Deserializer{}
	n, err := d.DeserializeInteger(resp)
	if err != nil || n != 3 {
		t.Errorf("expected 3, got resp=%q err=%v", resp, err)
	}
}

func TestHandlerLpushAndLpushAgain(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("lpush", "lpushok1", "1", "2", "3"))
	resp, _ := h.HandleCommand(respArrayI("lpush", "lpushok1", "4", "5"))
	d := &core.Resp2Deserializer{}
	n, err := d.DeserializeInteger(resp)
	if err != nil || n != 5 {
		t.Errorf("expected 5, got resp=%q err=%v", resp, err)
	}
}

func TestHandlerLrangeAfterMultipleLpush(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("lpush", "lpushok2", "1", "2", "3"))
	h.HandleCommand(respArrayI("lpush", "lpushok2", "4", "5"))
	resp, _ := h.HandleCommand(respArrayI("lrange", "lpushok2", "0", "10"))
	d := &core.Resp2Deserializer{}
	arr, err := d.DeserializeArray(resp)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"5", "4", "3", "2", "1"}
	if len(arr) != len(expected) {
		t.Fatalf("expected %d elements, got %d", len(expected), len(arr))
	}
	for i, exp := range expected {
		if arr[i].(string) != exp {
			t.Errorf("[%d] expected %q, got %v", i, exp, arr[i])
		}
	}
}

func TestHandlerRpush(t *testing.T) {
	h := newHandler()
	resp, _ := h.HandleCommand(respArrayI("rpush", "rpushok", "1", "2", "3"))
	d := &core.Resp2Deserializer{}
	n, err := d.DeserializeInteger(resp)
	if err != nil || n != 3 {
		t.Errorf("expected 3, got resp=%q err=%v", resp, err)
	}
}

func TestHandlerRpushAndRpushAgain(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("lpush", "rpushok1", "1", "2", "3"))
	resp, _ := h.HandleCommand(respArrayI("rpush", "rpushok1", "4", "5"))
	d := &core.Resp2Deserializer{}
	n, err := d.DeserializeInteger(resp)
	if err != nil || n != 5 {
		t.Errorf("expected 5, got resp=%q err=%v", resp, err)
	}
}

func TestHandlerLrangeAfterMultipleRpush(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("rpush", "rpush2", "1", "2", "3"))
	h.HandleCommand(respArrayI("rpush", "rpush2", "4", "5"))
	resp, _ := h.HandleCommand(respArrayI("lrange", "rpush2", "0", "10"))
	d := &core.Resp2Deserializer{}
	arr, err := d.DeserializeArray(resp)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"1", "2", "3", "4", "5"}
	if len(arr) != len(expected) {
		t.Fatalf("expected %d elements, got %d", len(expected), len(arr))
	}
	for i, exp := range expected {
		if arr[i].(string) != exp {
			t.Errorf("[%d] expected %q, got %v", i, exp, arr[i])
		}
	}
}

func TestHandlerFlushAll(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("set", "k1", "v1"))
	h.HandleCommand(respArrayI("flushall"))
	resp, _ := h.HandleCommand(respArrayI("exists", "k1"))
	d := &core.Resp2Deserializer{}
	n, _ := d.DeserializeInteger(resp)
	if n != 0 {
		t.Errorf("expected 0 after flushall, got %d", n)
	}
}

func TestHandlerUnknownCommand(t *testing.T) {
	h := newHandler()
	resp, _ := h.HandleCommand(respArrayI("UNKNOWNCMD", "arg"))
	if !strings.HasPrefix(resp, "-UNKCMDERR") {
		t.Errorf("expected UNKCMDERR, got %q", resp)
	}
}

func TestHandlerExitReturnsDisconnect(t *testing.T) {
	h := newHandler()
	_, disc := h.HandleCommand(respArrayI("exit"))
	if !disc {
		t.Error("expected disconnect=true for EXIT command")
	}
}

func TestHandlerSetWithExThenGetBeforeExpiry(t *testing.T) {
	h := newHandler()
	h.HandleCommand(respArrayI("set", "expkey", "hello", "ex", "10"))
	resp, _ := h.HandleCommand(respArrayI("get", "expkey"))
	d := &core.Resp2Deserializer{}
	result, err := d.DeserializeString(resp)
	if err != nil || result == nil || *result != "hello" {
		t.Errorf("expected 'hello', got resp=%q err=%v", resp, err)
	}
}
