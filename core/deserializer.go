package core

import (
	"fmt"
	"strconv"
	"strings"
)

// Resp2Deserializer decodes RESP2 wire-format messages.
type Resp2Deserializer struct{}

// DeserializeString decodes a simple string (+) or bulk string ($).
// Returns nil for a null bulk string ($-1\r\n).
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

// DeserializeError decodes a simple error (-).
func (d *Resp2Deserializer) DeserializeError(msg string) (error, error) {
	if len(msg) == 0 || msg[0] != SimpleErr {
		return nil, fmt.Errorf("unexpected type byte")
	}
	return fmt.Errorf("%s", d.parseSimpleErrorMsg(msg)), nil
}

// DeserializeInteger decodes a RESP2 integer (:).
func (d *Resp2Deserializer) DeserializeInteger(msg string) (int, error) {
	if len(msg) == 0 || msg[0] != Integer {
		return 0, fmt.Errorf("unexpected type byte")
	}
	return d.parseInteger(msg)
}

// DeserializeArray decodes a RESP2 array (*). Returns nil for null arrays.
func (d *Resp2Deserializer) DeserializeArray(msg string) ([]interface{}, error) {
	if len(msg) == 0 || msg[0] != Array {
		return nil, fmt.Errorf("unexpected type byte")
	}
	return d.parseArray(msg)
}

func (d *Resp2Deserializer) parseInteger(msg string) (int, error) {
	// format: ":99\r\n"
	end := strings.LastIndex(msg, CRLF)
	if end < 0 {
		return 0, fmt.Errorf("malformed integer")
	}
	return strconv.Atoi(msg[1:end])
}

func (d *Resp2Deserializer) parseArray(msg string) ([]interface{}, error) {
	tokens := strings.Split(msg, CRLF)
	if len(tokens) == 0 {
		return nil, fmt.Errorf("malformed array")
	}
	arrSizeStr := tokens[0][1:]
	arrSize, err := strconv.Atoi(arrSizeStr)
	if err != nil {
		return nil, fmt.Errorf("malformed array size: %w", err)
	}
	if arrSize == -1 {
		return nil, nil
	}
	if arrSize == 0 {
		return []interface{}{}, nil
	}

	items := make([]interface{}, arrSize)
	i := 1
	j := 0
	for j < arrSize && i < len(tokens) {
		token := tokens[i]
		if len(token) == 0 {
			i++
			continue
		}
		switch token[0] {
		case BulkStr:
			// next token is the actual string value
			if i+1 < len(tokens) {
				items[j] = tokens[i+1]
				i += 2
			} else {
				i++
			}
		case Integer:
			n, err := strconv.Atoi(token[1:])
			if err != nil {
				return nil, fmt.Errorf("malformed integer in array: %w", err)
			}
			items[j] = n
			i++
		default:
			i++
			continue
		}
		j++
	}
	return items, nil
}

func (d *Resp2Deserializer) parseSimpleErrorMsg(msg string) string {
	end := strings.LastIndex(msg, CRLF)
	if end < 0 {
		return msg[1:]
	}
	return msg[1:end]
}

func (d *Resp2Deserializer) parseBulkString(msg string) (*string, error) {
	nullBulk := string(BulkStr) + "-1" + CRLF
	if msg == nullBulk {
		return nil, nil
	}
	// format: "$5\r\nhello\r\n"
	firstCRLF := strings.Index(msg, CRLF)
	if firstCRLF < 0 {
		return nil, fmt.Errorf("malformed bulk string")
	}
	lastCRLF := strings.LastIndex(msg, CRLF)
	content := strings.TrimSpace(msg[firstCRLF:lastCRLF])
	return &content, nil
}

func (d *Resp2Deserializer) parseSimpleString(msg string) string {
	end := strings.Index(msg, CRLF)
	if end < 0 {
		return msg[1:]
	}
	return msg[1:end]
}
