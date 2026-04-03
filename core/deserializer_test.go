package core_test

import (
	"testing"

	"github.com/rxrav/ezcache-go/core"
)

func TestDeserializeSimpleString(t *testing.T) {
	d := &core.Resp2Deserializer{}
	msg := "+OK\r\n"
	result, err := d.DeserializeString(msg)
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || *result != "OK" {
		t.Errorf("expected 'OK', got %v", result)
	}
}

func TestDeserializeBulkString(t *testing.T) {
	d := &core.Resp2Deserializer{}
	msg := "$12\r\nhello\rwo\nrld\r\n"
	expected := "hello\rwo\nrld"
	result, err := d.DeserializeString(msg)
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || *result != expected {
		t.Errorf("expected %q, got %v", expected, result)
	}
}

func TestDeserializeAnotherBulkString(t *testing.T) {
	d := &core.Resp2Deserializer{}
	msg := "$5\r\nhello\r\n"
	result, err := d.DeserializeString(msg)
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || *result != "hello" {
		t.Errorf("expected 'hello', got %v", result)
	}
}

func TestDeserializeNullString(t *testing.T) {
	d := &core.Resp2Deserializer{}
	result, err := d.DeserializeString("$-1\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if result != nil {
		t.Errorf("expected nil, got %v", result)
	}
}

func TestDeserializeEmptyString(t *testing.T) {
	d := &core.Resp2Deserializer{}
	result, err := d.DeserializeString("$0\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || *result != "" {
		t.Errorf("expected empty string, got %v", result)
	}
}

func TestDeserializeSimpleError(t *testing.T) {
	d := &core.Resp2Deserializer{}
	msg := "-test exception\r\n"
	result, err := d.DeserializeError(msg)
	if err != nil {
		t.Fatal(err)
	}
	if result.Error() != "test exception" {
		t.Errorf("expected 'test exception', got %q", result.Error())
	}
}

func TestDeserializePositiveInteger(t *testing.T) {
	d := &core.Resp2Deserializer{}
	result, err := d.DeserializeInteger(":99\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if result != 99 {
		t.Errorf("expected 99, got %d", result)
	}
}

func TestDeserializeNegativeInteger(t *testing.T) {
	d := &core.Resp2Deserializer{}
	result, err := d.DeserializeInteger(":-99\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if result != -99 {
		t.Errorf("expected -99, got %d", result)
	}
}

func TestDeserializeStrArray(t *testing.T) {
	d := &core.Resp2Deserializer{}
	msg := "*2\r\n$5\r\nhello\r\n$5\r\nworld\r\n"
	result, err := d.DeserializeArray(msg)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"hello", "world"}
	for i, exp := range expected {
		if result[i].(string) != exp {
			t.Errorf("[%d] expected %q, got %v", i, exp, result[i])
		}
	}
}

func TestDeserializeIntArray(t *testing.T) {
	d := &core.Resp2Deserializer{}
	msg := "*2\r\n:1\r\n:2\r\n"
	result, err := d.DeserializeArray(msg)
	if err != nil {
		t.Fatal(err)
	}
	expected := []int{1, 2}
	for i, exp := range expected {
		if result[i].(int) != exp {
			t.Errorf("[%d] expected %d, got %v", i, exp, result[i])
		}
	}
}

func TestDeserializeMixedArray(t *testing.T) {
	d := &core.Resp2Deserializer{}
	msg := "*2\r\n$5\r\nhello\r\n:2\r\n"
	result, err := d.DeserializeArray(msg)
	if err != nil {
		t.Fatal(err)
	}
	if result[0].(string) != "hello" {
		t.Errorf("expected 'hello', got %v", result[0])
	}
	if result[1].(int) != 2 {
		t.Errorf("expected 2, got %v", result[1])
	}
}

func TestDeserializeNullArray(t *testing.T) {
	d := &core.Resp2Deserializer{}
	result, err := d.DeserializeArray("*-1\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if result != nil {
		t.Errorf("expected nil, got %v", result)
	}
}

func TestDeserializeEmptyArray(t *testing.T) {
	d := &core.Resp2Deserializer{}
	result, err := d.DeserializeArray("*0\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 0 {
		t.Errorf("expected empty array, got %v", result)
	}
}
