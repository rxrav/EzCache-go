package cmd

import (
	"strings"

	"github.com/rxrav/ezcache-go/core"
)

type Rpush struct{ Base BaseCommand }

func (c *Rpush) Build(args []interface{}) Command {
	c.Base.Build(args)
	return c
}

func (c *Rpush) Validate() error {
	if !strings.EqualFold(c.Base.Cmd, "RPUSH") {
		return core.NewValidationError("Not correct use of 'rpush' command!")
	}
	if len(c.Base.Args) < 2 {
		return core.NewValidationError("Wrong number of arguments for 'rpush' command")
	}
	return nil
}

func (c *Rpush) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
	key := c.Base.Args[0]
	newItems := c.Base.Args[1:]

	var newList []string
	if mem.Has(key) {
		vw := mem.Get(key)
		if vw.ValueType != core.ValueTypeList {
			return nil, core.NewWrongTypeError("Operation against a key holding the wrong kind of value")
		}
		existing := vw.Value.([]string)
		newList = append(existing, newItems...)
	} else {
		newList = newItems
	}

	if err := mem.PutData(key, &core.ValueWrapper{Value: newList, ValueType: core.ValueTypeList}); err != nil {
		return nil, err
	}
	return &core.ValueWrapper{Value: len(newList), ValueType: core.ValueTypeNumber}, nil
}
