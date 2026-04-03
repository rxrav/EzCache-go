package cmd

import (
	"strings"

	"github.com/rxrav/ezcache-go/core"
)

type Lpush struct{ Base BaseCommand }

func (c *Lpush) Build(args []interface{}) Command {
	c.Base.Build(args)
	return c
}

func (c *Lpush) Validate() error {
	if !strings.EqualFold(c.Base.Cmd, "LPUSH") {
		return core.NewValidationError("Not correct use of 'lpush' command!")
	}
	if len(c.Base.Args) < 2 {
		return core.NewValidationError("Wrong number of arguments for 'lpush' command")
	}
	return nil
}

func (c *Lpush) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
	key := c.Base.Args[0]
	newItems := c.Base.Args[1:]

	// Reverse the new items so the last one becomes the head (Redis LPUSH semantic)
	reversed := make([]string, len(newItems))
	for i, v := range newItems {
		reversed[len(newItems)-1-i] = v
	}

	var newList []string
	if mem.Has(key) {
		vw := mem.Get(key)
		if vw.ValueType != core.ValueTypeList {
			return nil, core.NewWrongTypeError("Operation against a key holding the wrong kind of value")
		}
		existing := vw.Value.([]string)
		newList = append(reversed, existing...)
	} else {
		newList = reversed
	}

	if err := mem.PutData(key, &core.ValueWrapper{Value: newList, ValueType: core.ValueTypeList}); err != nil {
		return nil, err
	}
	return &core.ValueWrapper{Value: len(newList), ValueType: core.ValueTypeNumber}, nil
}
