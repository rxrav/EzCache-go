package core_test

import (
	"fmt"
	"testing"

	"github.com/rxrav/ezcache-go/core"
)

func TestSerializeSimpleString(t *testing.T) {
	s := &core.Resp2Serializer{}
	str := "hello world"
	expected := "+hello world\r\n"
	actual := s.SerializeString(&str, false)
	if actual != expected {
		t.Errorf("expected %q, got %q", expected, actual)
	}
}

func TestSerializeBulkString(t *testing.T) {
	s := &core.Resp2Serializer{}
	str := "hello\rwo\nrld"
	expected := "$12\r\nhello\rwo\nrld\r\n"
	actual := s.SerializeString(&str, true)
	if actual != expected {
		t.Errorf("expected %q, got %q", expected, actual)
	}
}

func TestSerializeAnotherBulkString(t *testing.T) {
	s := &core.Resp2Serializer{}
	str := "hello"
	expected := "$5\r\nhello\r\n"
	actual := s.SerializeString(&str, true)
	if actual != expected {
		t.Errorf("expected %q, got %q", expected, actual)
	}
}

func TestSerializeNullString(t *testing.T) {
	s := &core.Resp2Serializer{}
	expected := "$-1\r\n"
	actual := s.SerializeString(nil, true)
	if actual != expected {
		t.Errorf("expected %q, got %q", expected, actual)
	}
}

func TestSerializeEmptyString(t *testing.T) {
	s := &core.Resp2Serializer{}
	str := ""
	expected := "$0\r\n"
	actual := s.SerializeString(&str, true)
	if actual != expected {
		t.Errorf("expected %q, got %q", expected, actual)
	}
}

func TestShouldNotSerializeBulkStrAsSimpleStr(t *testing.T) {
	s := &core.Resp2Serializer{}
	str := "hello\rwo\nrld"
	expected := "-this is a bulk str, can't serialize as simple str\r\n"
	actual := s.SerializeString(&str, false)
	if actual != expected {
		t.Errorf("expected %q, got %q", expected, actual)
	}
}

func TestSerializeSimpleError(t *testing.T) {
	s := &core.Resp2Serializer{}
	err := fmt.Errorf("test exception")
	expected := "-test exception\r\n"
	actual := s.SerializeError(err)
	if actual != expected {
		t.Errorf("expected %q, got %q", expected, actual)
	}
}

func TestSerializePositiveInteger(t *testing.T) {
	s := &core.Resp2Serializer{}
	expected := ":99\r\n"
	actual := s.SerializeInt(99)
	if actual != expected {
		t.Errorf("expected %q, got %q", expected, actual)
	}
}

func TestSerializeNegativeInteger(t *testing.T) {
	s := &core.Resp2Serializer{}
	expected := ":-99\r\n"
	actual := s.SerializeInt(-99)
	if actual != expected {
		t.Errorf("expected %q, got %q", expected, actual)
	}
}

func TestSerializeStrArray(t *testing.T) {
	s := &core.Resp2Serializer{}
	arr := []interface{}{"hello", "world"}
	expected := "*2\r\n$5\r\nhello\r\n$5\r\nworld\r\n"
	actual := s.SerializeArray(arr)
	if actual != expected {
		t.Errorf("expected %q, got %q", expected, actual)
	}
}

func TestSerializeIntArray(t *testing.T) {
	s := &core.Resp2Serializer{}
	arr := []interface{}{1, 2}
	expected := "*2\r\n:1\r\n:2\r\n"
	actual := s.SerializeArray(arr)
	if actual != expected {
		t.Errorf("expected %q, got %q", expected, actual)
	}
}

func TestSerializeMixedArray(t *testing.T) {
	s := &core.Resp2Serializer{}
	arr := []interface{}{"hello", 2}
	expected := "*2\r\n$5\r\nhello\r\n:2\r\n"
	actual := s.SerializeArray(arr)
	if actual != expected {
		t.Errorf("expected %q, got %q", expected, actual)
	}
}

func TestSerializeNullArray(t *testing.T) {
	s := &core.Resp2Serializer{}
	expected := "*-1\r\n"
	actual := s.SerializeArray(nil)
	if actual != expected {
		t.Errorf("expected %q, got %q", expected, actual)
	}
}

func TestSerializeEmptyArray(t *testing.T) {
	s := &core.Resp2Serializer{}
	arr := []interface{}{}
	expected := "*0\r\n"
	actual := s.SerializeArray(arr)
	if actual != expected {
		t.Errorf("expected %q, got %q", expected, actual)
	}
}
