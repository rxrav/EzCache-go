package cmd

import (
	"strconv"
	"strings"

	"github.com/rxrav/ezcache-go/core"
)

type Lrange struct {
	Base     BaseCommand
	startIdx int
	endIdx   int
}

func (c *Lrange) Build(args []interface{}) Command {
	c.Base.Build(args)
	return c
}

func (c *Lrange) Validate() error {
	if !strings.EqualFold(c.Base.Cmd, "LRANGE") {
		return core.NewValidationError("Not correct use of 'lrange' command!")
	}
	if len(c.Base.Args) != 3 {
		return core.NewValidationError("Wrong number of arguments for 'lrange' command")
	}
	start, err := strconv.Atoi(c.Base.Args[1])
	if err != nil {
		return core.NewValidationError("'lrange' works on a startIdx and endIdx which are numbers")
	}
	end, err := strconv.Atoi(c.Base.Args[2])
	if err != nil {
		return core.NewValidationError("'lrange' works on a startIdx and endIdx which are numbers")
	}
	c.startIdx = start
	c.endIdx = end
	return nil
}

func (c *Lrange) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
	key := c.Base.Args[0]

	if !mem.Has(key) {
		return &core.ValueWrapper{Value: []string{}, ValueType: core.ValueTypeList}, nil
	}

	vw := mem.Get(key)
	if vw.ValueType != core.ValueTypeList {
		return nil, core.NewWrongTypeError("Key is not mapped to a list")
	}

	list := vw.Value.([]string)
	start := c.startIdx
	end := c.endIdx

	if start > len(list) || start > end {
		start = 0
	}
	if end < start || end > len(list) {
		end = len(list)
	}

	result := make([]string, end-start)
	copy(result, list[start:end])
	return &core.ValueWrapper{Value: result, ValueType: core.ValueTypeList}, nil
}
