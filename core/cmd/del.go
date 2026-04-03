package cmd

import (
	"strings"

	"github.com/rxrav/ezcache-go/core"
)

type Del struct{ Base BaseCommand }

func (c *Del) Build(args []interface{}) Command {
	c.Base.Build(args)
	return c
}

func (c *Del) Validate() error {
	if !strings.EqualFold(c.Base.Cmd, "DEL") {
		return core.NewValidationError("Not correct use of 'del' command!")
	}
	if len(c.Base.Args) == 0 {
		return core.NewValidationError("Need to pass key(s)")
	}
	return nil
}

func (c *Del) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
	// Single write-lock for all keys — N times fewer lock acquisitions.
	count := mem.RemoveMany(c.Base.Args)
	return &core.ValueWrapper{Value: count, ValueType: core.ValueTypeNumber}, nil
}
