package cmd

import (
	"strings"
	"time"

	"github.com/rxrav/ezcache-go/core"
)

type Get struct{ Base BaseCommand }

func (c *Get) Build(args []interface{}) Command {
	c.Base.Build(args)
	return c
}

func (c *Get) Validate() error {
	if !strings.EqualFold(c.Base.Cmd, "GET") {
		return core.NewValidationError("Not correct use of 'get' command!")
	}
	if len(c.Base.Args) != 1 {
		return core.NewValidationError("Incorrect number of args")
	}
	return nil
}

func (c *Get) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
	key := c.Base.Args[0]
	// Single read-lock for both value and expiry metadata — eliminates TOCTOU race.
	obj, expMd := mem.GetWithExpiry(key)

	expired := expMd != nil && hasExpired(expMd)

	if obj == nil {
		return nil, nil
	}
	if expired {
		mem.Remove(key)
		return nil, nil
	}
	switch obj.ValueType {
	case core.ValueTypeString:
		return &core.ValueWrapper{Value: obj.Value.(string), ValueType: core.ValueTypeString}, nil
	case core.ValueTypeNumber:
		return &core.ValueWrapper{Value: obj.Value.(int), ValueType: core.ValueTypeNumber}, nil
	default:
		return nil, core.NewWrongTypeError("Operation against a key holding the wrong kind of value")
	}
}

func hasExpired(em *core.ExpiryMetadata) bool {
	return time.Now().UnixMilli()-em.SetAt > em.ValidFor
}
