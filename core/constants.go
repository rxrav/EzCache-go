package core

const (
	CR   = '\r'
	LF   = '\n'
	CRLF = "\r\n"

	// First byte of each RESP2 type
	SimpleStr = '+'
	SimpleErr = '-'
	Integer   = ':'
	BulkStr   = '$'
	Array     = '*'

	Separator             = "\n__SEP__\n"
	DatFileNameAtCurrPath = "./ezcache.backup"

	PermittedMemoryThreshold = 0.8
	MaxBufferSize            = 4096
)
