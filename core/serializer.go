package core

import (
	"fmt"
	"strings"
)

// Resp2Serializer encodes values into the RESP2 wire format.
type Resp2Serializer struct{}

// SerializeString serializes a string as either a simple string (+) or bulk string ($).
// isBulk must be true for strings that may contain CR or LF.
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
	// simple string — reject if it contains CR or LF
	if str == nil {
		return s.SerializeError(fmt.Errorf("cannot serialize nil as simple string"))
	}
	if strings.ContainsRune(*str, CR) || strings.ContainsRune(*str, LF) {
		return s.SerializeError(fmt.Errorf("this is a bulk str, can't serialize as simple str"))
	}
	return string(SimpleStr) + *str + CRLF
}

// SerializeError serializes a runtime error as a RESP2 simple error (-).
func (s *Resp2Serializer) SerializeError(err error) string {
	return string(SimpleErr) + err.Error() + CRLF
}

// SerializeInt serializes an integer as a RESP2 integer (:).
func (s *Resp2Serializer) SerializeInt(n int) string {
	return fmt.Sprintf("%c%d%s", Integer, n, CRLF)
}

// SerializeArray serializes a []interface{} where elements may be string or int.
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

// SerializeStringArray serializes a []string as a RESP2 array of bulk strings.
func (s *Resp2Serializer) SerializeStringArray(arr []string) string {
	ifaces := make([]interface{}, len(arr))
	for i, v := range arr {
		ifaces[i] = v
	}
	return s.SerializeArray(ifaces)
}
