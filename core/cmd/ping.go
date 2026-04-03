package cmd

import (
	"strings"

	"github.com/rxrav/ezcache-go/core"
)

type Ping struct{ Base BaseCommand }

func (c *Ping) Build(args []interface{}) Command {
	c.Base.Build(args)
	return c
}

func (c *Ping) Validate() error {
	if !strings.EqualFold(c.Base.Cmd, "PING") {
		return core.NewValidationError("Not correct use of 'ping' command!")
	}
	return nil
}

func (c *Ping) Execute(_ *core.Memory) (*core.ValueWrapper, error) {
	return &core.ValueWrapper{Value: "PONG", ValueType: core.ValueTypeString}, nil
}
