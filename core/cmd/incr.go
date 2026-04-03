package cmd

import (
	"strings"

	"github.com/rxrav/ezcache-go/core"
)

type Incr struct{ Base BaseCommand }

func (c *Incr) Build(args []interface{}) Command {
	c.Base.Build(args)
	return c
}

func (c *Incr) Validate() error {
	if !strings.EqualFold(c.Base.Cmd, "INCR") {
		return core.NewValidationError("Not correct use of 'incr' command!")
	}
	if len(c.Base.Args) != 1 {
		return core.NewValidationError("Need to pass exactly one key")
	}
	return nil
}

func (c *Incr) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
	key := c.Base.Args[0]
	if mem.Has(key) {
		vw := mem.Get(key)
		if vw.ValueType != core.ValueTypeNumber {
			return nil, core.NewWrongTypeError("Not a valid number type")
		}
		n := vw.Value.(int) + 1
		if err := mem.PutData(key, &core.ValueWrapper{Value: n, ValueType: core.ValueTypeNumber}); err != nil {
			return nil, err
		}
		return &core.ValueWrapper{Value: n, ValueType: core.ValueTypeNumber}, nil
	}
	n := 1
	if err := mem.PutData(key, &core.ValueWrapper{Value: n, ValueType: core.ValueTypeNumber}); err != nil {
		return nil, err
	}
	return &core.ValueWrapper{Value: n, ValueType: core.ValueTypeNumber}, nil
}
