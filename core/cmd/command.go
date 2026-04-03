package cmd

import (
	"github.com/rxrav/ezcache-go/core"
)

// Command is the interface every cache command must satisfy.
type Command interface {
	// Build populates the command from the raw RESP-decoded args slice.
	// args[0] is the command name, args[1:] are the arguments.
	Build(args []interface{}) Command
	// Validate checks argument count and semantics before execution.
	Validate() error
	// Execute runs the command against the memory store.
	Execute(mem *core.Memory) (*core.ValueWrapper, error)
}

// BaseCommand holds the raw command name and argument strings,
// shared by all concrete command implementations.
type BaseCommand struct {
	Cmd  string
	Args []string
}

// Build populates BaseCommand from the deserialised array.
func (b *BaseCommand) Build(args []interface{}) {
	if len(args) == 0 {
		return
	}
	b.Cmd = toString(args[0])
	b.Args = make([]string, len(args)-1)
	for i := 1; i < len(args); i++ {
		b.Args[i-1] = toString(args[i])
	}
}

func toString(v interface{}) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	default:
		return ""
	}
}
