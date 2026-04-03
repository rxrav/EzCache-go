package cmd

import (
	"strings"

	"github.com/rxrav/ezcache-go/core"
)

type FlushAll struct{ Base BaseCommand }

func (c *FlushAll) Build(args []interface{}) Command {
	c.Base.Build(args)
	return c
}

func (c *FlushAll) Validate() error {
	if !strings.EqualFold(c.Base.Cmd, "FLUSHALL") {
		return core.NewValidationError("Not correct use of 'flushall' command!")
	}
	if len(c.Base.Args) != 0 {
		return core.NewValidationError("Doesn't need additional args, only run 'flushall'")
	}
	return nil
}

func (c *FlushAll) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
	mem.FullFlush()
	msg := "OK (Note, this doesn't clear any file created using 'save' command.\nAfter 'flushall', run 'save' to save current memory state"
	return &core.ValueWrapper{Value: msg, ValueType: core.ValueTypeString}, nil
}
