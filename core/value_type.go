package core

type ValueType int

const (
	ValueTypeString ValueType = iota
	ValueTypeNumber
	ValueTypeList
)

func (v ValueType) String() string {
	switch v {
	case ValueTypeString:
		return "STRING"
	case ValueTypeNumber:
		return "NUMBER"
	case ValueTypeList:
		return "LIST"
	default:
		return "UNKNOWN"
	}
}
