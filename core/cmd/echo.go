package cmd

import (
	"strings"

	"github.com/rxrav/ezcache-go/core"
)

type Echo struct{ Base BaseCommand }

func (c *Echo) Build(args []interface{}) Command {
	c.Base.Build(args)
	return c
}

func (c *Echo) Validate() error {
	if !strings.EqualFold(c.Base.Cmd, "ECHO") {
		return core.NewValidationError("Not correct use of 'echo' command!")
	}
	if len(c.Base.Args) != 1 {
		return core.NewValidationError("Too many arguments, for multiple tokens wrap them in double quotes")
	}
	return nil
}

func (c *Echo) Execute(_ *core.Memory) (*core.ValueWrapper, error) {
	return &core.ValueWrapper{Value: c.Base.Args[0], ValueType: core.ValueTypeString}, nil
}
