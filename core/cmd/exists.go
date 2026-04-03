package cmd

import (
	"strings"

	"github.com/rxrav/ezcache-go/core"
)

type Exists struct{ Base BaseCommand }

func (c *Exists) Build(args []interface{}) Command {
	c.Base.Build(args)
	return c
}

func (c *Exists) Validate() error {
	if !strings.EqualFold(c.Base.Cmd, "EXISTS") {
		return core.NewValidationError("Not correct use of 'exists' command!")
	}
	if len(c.Base.Args) == 0 {
		return core.NewValidationError("Need to pass key(s)")
	}
	return nil
}

func (c *Exists) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
	// Single read-lock for all keys — N times fewer lock acquisitions.
	count := mem.HasMany(c.Base.Args)
	return &core.ValueWrapper{Value: count, ValueType: core.ValueTypeNumber}, nil
}
