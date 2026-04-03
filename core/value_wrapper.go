package core

import (
	"encoding/json"
	"fmt"
)

// ValueWrapper holds a stored value together with its type.
// Value is one of: string, int, or []string depending on ValueType.
type ValueWrapper struct {
	Value     any
	ValueType ValueType
}

// --- JSON persistence support ---

type valueWrapperJSON struct {
	Value     json.RawMessage `json:"value"`
	ValueType string          `json:"valueType"`
}

func (v ValueWrapper) MarshalJSON() ([]byte, error) {
	raw, err := json.Marshal(v.Value)
	if err != nil {
		return nil, err
	}
	return json.Marshal(valueWrapperJSON{
		Value:     raw,
		ValueType: v.ValueType.String(),
	})
}

func (v *ValueWrapper) UnmarshalJSON(data []byte) error {
	var j valueWrapperJSON
	if err := json.Unmarshal(data, &j); err != nil {
		return err
	}
	switch j.ValueType {
	case "STRING":
		v.ValueType = ValueTypeString
		var s string
		if err := json.Unmarshal(j.Value, &s); err != nil {
			return err
		}
		v.Value = s
	case "NUMBER":
		v.ValueType = ValueTypeNumber
		var n int
		if err := json.Unmarshal(j.Value, &n); err != nil {
			return err
		}
		v.Value = n
	case "LIST":
		v.ValueType = ValueTypeList
		var l []string
		if err := json.Unmarshal(j.Value, &l); err != nil {
			return err
		}
		v.Value = l
	default:
		return fmt.Errorf("unknown value type: %s", j.ValueType)
	}
	return nil
}
