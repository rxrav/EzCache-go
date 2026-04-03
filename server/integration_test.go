package server_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rxrav/ezcache-go/client"
	"github.com/rxrav/ezcache-go/core"
	"github.com/rxrav/ezcache-go/server"
)

// ---- shared server lifecycle ----

var (
	testServer *server.EzCacheServer
	startOnce  sync.Once
)

func getServer(t *testing.T) {
	t.Helper()
	startOnce.Do(func() {
		testServer = server.NewEzCacheServer()
		go func() {
			if err := testServer.Start(); err != nil {
				// server stopped — expected on shutdown
			}
		}()
		// give the server a moment to bind
		time.Sleep(200 * time.Millisecond)
	})
}

// ---- RESP helpers ----

func buildCmd(parts ...string) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("*%d\r\n", len(parts)))
	for _, p := range parts {
		sb.WriteString(fmt.Sprintf("$%d\r\n%s\r\n", len(p), p))
	}
	return sb.String()
}

func newClient(t *testing.T, name string) *client.TestClient {
	t.Helper()
	c := client.NewTestClient(name)
	if err := c.TryConnect(); err != nil {
		t.Fatalf("client %s could not connect: %v", name, err)
	}
	return c
}

var deser = &core.Resp2Deserializer{}

func strResp(t *testing.T, resp string) string {
	t.Helper()
	result, err := deser.DeserializeString(resp)
	if err != nil {
		t.Fatalf("DeserializeString(%q): %v", resp, err)
	}
	if result == nil {
		return ""
	}
	return *result
}

func intResp(t *testing.T, resp string) int {
	t.Helper()
	n, err := deser.DeserializeInteger(resp)
	if err != nil {
		t.Fatalf("DeserializeInteger(%q): %v", resp, err)
	}
	return n
}

// ---- Tests ----

func TestConnectAndDisconnect(t *testing.T) {
	getServer(t)
	c := newClient(t, "connect-test")
	c.Disconnect()
}

func TestIntegrationPing(t *testing.T) {
	getServer(t)
	c := newClient(t, "ping")
	defer c.Disconnect()

	resp, err := c.Send(buildCmd("ping"))
	if err != nil {
		t.Fatal(err)
	}
	result := strResp(t, resp)
	if result != "PONG" {
		t.Errorf("expected PONG, got %q", result)
	}
}

func TestIntegrationEcho(t *testing.T) {
	getServer(t)
	c := newClient(t, "echo")
	defer c.Disconnect()

	resp, err := c.Send(buildCmd("echo", "hello world"))
	if err != nil {
		t.Fatal(err)
	}
	result := strResp(t, resp)
	if result != "hello world" {
		t.Errorf("expected 'hello world', got %q", result)
	}
}

func TestIntegrationSet(t *testing.T) {
	getServer(t)
	c := newClient(t, "set")
	defer c.Disconnect()

	resp, err := c.Send(buildCmd("set", "name", "john"))
	if err != nil {
		t.Fatal(err)
	}
	if strResp(t, resp) != "OK" {
		t.Errorf("expected OK, got %q", resp)
	}
}

func TestIntegrationGet(t *testing.T) {
	getServer(t)
	c := newClient(t, "get")
	defer c.Disconnect()

	c.Send(buildCmd("set", "name", "jane"))
	resp, err := c.Send(buildCmd("get", "name"))
	if err != nil {
		t.Fatal(err)
	}
	if strResp(t, resp) != "jane" {
		t.Errorf("expected 'jane', got %q", resp)
	}
}

func TestIntegrationGetNullForNonExistentKey(t *testing.T) {
	getServer(t)
	c := newClient(t, "get-null")
	defer c.Disconnect()

	resp, err := c.Send(buildCmd("get", "does-not-exist-xyz"))
	if err != nil {
		t.Fatal(err)
	}
	result, err2 := deser.DeserializeString(resp)
	if err2 != nil {
		t.Fatal(err2)
	}
	if result != nil {
		t.Errorf("expected nil, got %q", *result)
	}
}

func TestIntegrationSetWithExThenGetBeforeExpiry(t *testing.T) {
	getServer(t)
	c := newClient(t, "ex-before")
	defer c.Disconnect()

	c.Send(buildCmd("set", "name-ex", "jim", "ex", "4"))
	resp, _ := c.Send(buildCmd("get", "name-ex"))
	if strResp(t, resp) != "jim" {
		t.Errorf("expected 'jim', got %q", resp)
	}
}

func TestIntegrationSetWithExThenWaitThenGetNull(t *testing.T) {
	getServer(t)
	c := newClient(t, "ex-expire")
	defer c.Disconnect()

	c.Send(buildCmd("set", "name-ex-wait", "jim", "ex", "1"))
	time.Sleep(1500 * time.Millisecond)
	resp, _ := c.Send(buildCmd("get", "name-ex-wait"))
	result, _ := deser.DeserializeString(resp)
	if result != nil {
		t.Errorf("expected nil after expiry, got %q", *result)
	}
}

func TestIntegrationSetWithPxThenWaitThenGetNull(t *testing.T) {
	getServer(t)
	c := newClient(t, "px-expire")
	defer c.Disconnect()

	c.Send(buildCmd("set", "name-px-wait", "jimmy", "px", "500"))
	time.Sleep(1000 * time.Millisecond)
	resp, _ := c.Send(buildCmd("get", "name-px-wait"))
	result, _ := deser.DeserializeString(resp)
	if result != nil {
		t.Errorf("expected nil after px expiry, got %q", *result)
	}
}

func TestIntegrationSetNegativeExTime(t *testing.T) {
	getServer(t)
	c := newClient(t, "neg-ex")
	defer c.Disconnect()

	resp, _ := c.Send(buildCmd("set", "k", "v", "ex", "-4"))
	if !strings.HasPrefix(resp, "-VALERR Time is in past") {
		t.Errorf("expected VALERR, got %q", resp)
	}
}

func TestIntegrationSetNegativePxTime(t *testing.T) {
	getServer(t)
	c := newClient(t, "neg-px")
	defer c.Disconnect()

	resp, _ := c.Send(buildCmd("set", "k", "v", "px", "-4"))
	if !strings.HasPrefix(resp, "-VALERR Time is in past") {
		t.Errorf("expected VALERR, got %q", resp)
	}
}

func TestIntegrationSetWithNxWhenKeyNotThere(t *testing.T) {
	getServer(t)
	c := newClient(t, "nx-new")
	defer c.Disconnect()

	resp, _ := c.Send(buildCmd("set", "newkeynx-int", "john", "nx"))
	if strResp(t, resp) != "OK" {
		t.Errorf("expected OK, got %q", resp)
	}
}

func TestIntegrationSetWithNxWhenKeyThere(t *testing.T) {
	getServer(t)
	c := newClient(t, "nx-exists")
	defer c.Disconnect()

	c.Send(buildCmd("set", "newkey-nx-int", "john"))
	resp, _ := c.Send(buildCmd("set", "newkey-nx-int", "john doe", "nx"))
	result, _ := deser.DeserializeString(resp)
	if result != nil {
		t.Errorf("expected nil for NX on existing key, got %q", *result)
	}
}

func TestIntegrationSetWithXxWhenKeyThere(t *testing.T) {
	getServer(t)
	c := newClient(t, "xx-exists")
	defer c.Disconnect()

	c.Send(buildCmd("set", "newkey-xx-int", "john"))
	resp, _ := c.Send(buildCmd("set", "newkey-xx-int", "john doe", "xx"))
	if strResp(t, resp) != "OK" {
		t.Errorf("expected OK, got %q", resp)
	}
}

func TestIntegrationSetWithXxWhenKeyNotThere(t *testing.T) {
	getServer(t)
	c := newClient(t, "xx-new")
	defer c.Disconnect()

	resp, _ := c.Send(buildCmd("set", "newkey-xxnot-int", "val", "xx"))
	result, _ := deser.DeserializeString(resp)
	if result != nil {
		t.Errorf("expected nil for XX on missing key, got %q", *result)
	}
}

func TestIntegrationSetBadOpt(t *testing.T) {
	getServer(t)
	c := newClient(t, "bad-opt")
	defer c.Disconnect()

	resp, _ := c.Send(buildCmd("set", "x", "10", "qx"))
	if !strings.HasPrefix(resp, "-VALERR Hmm.. seems like a syntax error") {
		t.Errorf("expected syntax VALERR, got %q", resp)
	}
}

func TestIntegrationSetBadOptAfterNx(t *testing.T) {
	getServer(t)
	c := newClient(t, "bad-opt-nx")
	defer c.Disconnect()

	resp, _ := c.Send(buildCmd("set", "x", "10", "nx", "qx"))
	if !strings.HasPrefix(resp, "-VALERR Hmm.. seems like a syntax error") {
		t.Errorf("expected syntax VALERR, got %q", resp)
	}
}

func TestIntegrationSetBadExpTime(t *testing.T) {
	getServer(t)
	c := newClient(t, "bad-time")
	defer c.Disconnect()

	resp, _ := c.Send(buildCmd("set", "x", "10", "ex", "I00"))
	if !strings.HasPrefix(resp, "-VALERR Time value is not a number") {
		t.Errorf("expected time VALERR, got %q", resp)
	}
}

func TestIntegrationSetMisplacedNumber(t *testing.T) {
	getServer(t)
	c := newClient(t, "misplaced")
	defer c.Disconnect()

	resp, _ := c.Send(buildCmd("set", "x", "10", "xx", "100"))
	if !strings.HasPrefix(resp, "-VALERR Misplaced number value") {
		t.Errorf("expected misplaced VALERR, got %q", resp)
	}
}

func TestIntegrationSetSyntaxErrNoPxValue(t *testing.T) {
	getServer(t)
	c := newClient(t, "syntax-nopx")
	defer c.Disconnect()

	resp, _ := c.Send(buildCmd("set", "x", "10", "xx", "px"))
	if !strings.HasPrefix(resp, "-VALERR") {
		t.Errorf("expected VALERR, got %q", resp)
	}
}

func TestIntegrationExistsCountsKeys(t *testing.T) {
	getServer(t)
	c := newClient(t, "exists-count")
	defer c.Disconnect()

	c.Send(buildCmd("set", "ename1", "john"))
	c.Send(buildCmd("set", "ename2", "jim"))
	resp, _ := c.Send(buildCmd("exists", "ename1", "ename2"))
	if intResp(t, resp) != 2 {
		t.Errorf("expected 2, got %q", resp)
	}
}

func TestIntegrationExistsCountsMultipleTimes(t *testing.T) {
	getServer(t)
	c := newClient(t, "exists-multi")
	defer c.Disconnect()

	c.Send(buildCmd("set", "mname1", "john"))
	c.Send(buildCmd("set", "mname2", "jim"))
	resp, _ := c.Send(buildCmd("exists", "mname1", "mname1", "mname2", "mname10"))
	if intResp(t, resp) != 3 {
		t.Errorf("expected 3, got %q", resp)
	}
}

func TestIntegrationExistsNonExistentIsZero(t *testing.T) {
	getServer(t)
	c := newClient(t, "exists-zero")
	defer c.Disconnect()

	resp, _ := c.Send(buildCmd("exists", "ghost99"))
	if intResp(t, resp) != 0 {
		t.Errorf("expected 0, got %q", resp)
	}
}

func TestIntegrationDelOne(t *testing.T) {
	getServer(t)
	c := newClient(t, "del-one")
	defer c.Disconnect()

	c.Send(buildCmd("set", "del-k1", "v"))
	resp, _ := c.Send(buildCmd("del", "del-k1"))
	if intResp(t, resp) != 1 {
		t.Errorf("expected 1, got %q", resp)
	}
}

func TestIntegrationDelMultiple(t *testing.T) {
	getServer(t)
	c := newClient(t, "del-multi")
	defer c.Disconnect()

	c.Send(buildCmd("set", "dm1", "a"))
	c.Send(buildCmd("set", "dm2", "b"))
	c.Send(buildCmd("set", "dm3", "c"))
	resp, _ := c.Send(buildCmd("del", "dm1", "dm2", "dm3"))
	if intResp(t, resp) != 3 {
		t.Errorf("expected 3, got %q", resp)
	}
}

func TestIntegrationIncrByOne(t *testing.T) {
	getServer(t)
	c := newClient(t, "incr-one")
	defer c.Disconnect()

	c.Send(buildCmd("set", "ikey1", "1"))
	resp, _ := c.Send(buildCmd("incr", "ikey1"))
	if intResp(t, resp) != 2 {
		t.Errorf("expected 2, got %q", resp)
	}
}

func TestIntegrationIncrFromZero(t *testing.T) {
	getServer(t)
	c := newClient(t, "incr-zero")
	defer c.Disconnect()

	resp, _ := c.Send(buildCmd("incr", "incr-none-int"))
	if intResp(t, resp) != 1 {
		t.Errorf("expected 1, got %q", resp)
	}
}

func TestIntegrationIncrWrongType(t *testing.T) {
	getServer(t)
	c := newClient(t, "incr-err")
	defer c.Disconnect()

	c.Send(buildCmd("set", "incr-str", "1b"))
	resp, _ := c.Send(buildCmd("incr", "incr-str"))
	if !strings.HasPrefix(resp, "-WRONGTYPE Not a valid number type") {
		t.Errorf("expected WRONGTYPE, got %q", resp)
	}
}

func TestIntegrationDecrByOne(t *testing.T) {
	getServer(t)
	c := newClient(t, "decr-one")
	defer c.Disconnect()

	c.Send(buildCmd("set", "dkey1", "2"))
	resp, _ := c.Send(buildCmd("decr", "dkey1"))
	if intResp(t, resp) != 1 {
		t.Errorf("expected 1, got %q", resp)
	}
}

func TestIntegrationDecrFromZero(t *testing.T) {
	getServer(t)
	c := newClient(t, "decr-zero")
	defer c.Disconnect()

	resp, _ := c.Send(buildCmd("decr", "decr-none-int"))
	if intResp(t, resp) != -1 {
		t.Errorf("expected -1, got %q", resp)
	}
}

func TestIntegrationDecrWrongType(t *testing.T) {
	getServer(t)
	c := newClient(t, "decr-err")
	defer c.Disconnect()

	c.Send(buildCmd("set", "decr-str", "1b"))
	resp, _ := c.Send(buildCmd("decr", "decr-str"))
	if !strings.HasPrefix(resp, "-WRONGTYPE Not a valid number type") {
		t.Errorf("expected WRONGTYPE, got %q", resp)
	}
}

func TestIntegrationLpush(t *testing.T) {
	getServer(t)
	c := newClient(t, "lpush")
	defer c.Disconnect()

	resp, _ := c.Send(buildCmd("lpush", "lp1", "1", "2", "3"))
	if intResp(t, resp) != 3 {
		t.Errorf("expected 3, got %q", resp)
	}
}

func TestIntegrationLpushAndLpushAgain(t *testing.T) {
	getServer(t)
	c := newClient(t, "lpush2")
	defer c.Disconnect()

	c.Send(buildCmd("lpush", "lp2", "1", "2", "3"))
	resp, _ := c.Send(buildCmd("lpush", "lp2", "4", "5"))
	if intResp(t, resp) != 5 {
		t.Errorf("expected 5, got %q", resp)
	}
}

func TestIntegrationLrangeAfterMultipleLpush(t *testing.T) {
	getServer(t)
	c := newClient(t, "lrange-lpush")
	defer c.Disconnect()

	c.Send(buildCmd("lpush", "lp3", "1", "2", "3"))
	c.Send(buildCmd("lpush", "lp3", "4", "5"))
	resp, _ := c.Send(buildCmd("lrange", "lp3", "0", "10"))
	arr, err := deser.DeserializeArray(resp)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"5", "4", "3", "2", "1"}
	if len(arr) != len(expected) {
		t.Fatalf("expected %d elements, got %d: %v", len(expected), len(arr), arr)
	}
	for i, exp := range expected {
		if arr[i].(string) != exp {
			t.Errorf("[%d] expected %q, got %v", i, exp, arr[i])
		}
	}
}

func TestIntegrationRpush(t *testing.T) {
	getServer(t)
	c := newClient(t, "rpush")
	defer c.Disconnect()

	resp, _ := c.Send(buildCmd("rpush", "rp1", "1", "2", "3"))
	if intResp(t, resp) != 3 {
		t.Errorf("expected 3, got %q", resp)
	}
}

func TestIntegrationRpushAndRpushAgain(t *testing.T) {
	getServer(t)
	c := newClient(t, "rpush2")
	defer c.Disconnect()

	c.Send(buildCmd("lpush", "rp2", "1", "2", "3"))
	resp, _ := c.Send(buildCmd("rpush", "rp2", "4", "5"))
	if intResp(t, resp) != 5 {
		t.Errorf("expected 5, got %q", resp)
	}
}

func TestIntegrationLrangeAfterMultipleRpush(t *testing.T) {
	getServer(t)
	c := newClient(t, "lrange-rpush")
	defer c.Disconnect()

	c.Send(buildCmd("rpush", "rp3", "1", "2", "3"))
	c.Send(buildCmd("rpush", "rp3", "4", "5"))
	resp, _ := c.Send(buildCmd("lrange", "rp3", "0", "10"))
	arr, err := deser.DeserializeArray(resp)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"1", "2", "3", "4", "5"}
	if len(arr) != len(expected) {
		t.Fatalf("expected %d elements, got %d: %v", len(expected), len(arr), arr)
	}
	for i, exp := range expected {
		if arr[i].(string) != exp {
			t.Errorf("[%d] expected %q, got %v", i, exp, arr[i])
		}
	}
}
