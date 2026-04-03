package cmd

import (
	"fmt"
	"strings"

	"github.com/rxrav/ezcache-go/core"
)

// CommandHandler dispatches incoming RESP2-encoded command strings.
type CommandHandler struct {
	Serializer   *core.Resp2Serializer
	Deserializer *core.Resp2Deserializer
	Memory       *core.Memory
}

func NewCommandHandler(mem *core.Memory) *CommandHandler {
	return &CommandHandler{
		Serializer:   &core.Resp2Serializer{},
		Deserializer: &core.Resp2Deserializer{},
		Memory:       mem,
	}
}

// HandleCommand processes a raw RESP2 command string and returns a RESP2 response string.
// Returns ("", true) when the client requests disconnection (EXIT).
func (h *CommandHandler) HandleCommand(command string) (string, bool) {
	if len(command) == 0 || command[0] != core.Array {
		return h.Serializer.SerializeError(fmt.Errorf("Command should be an array of bulk str")), false
	}

	args, err := h.Deserializer.DeserializeArray(command)
	if err != nil {
		return h.Serializer.SerializeError(err), false
	}
	if len(args) == 0 {
		return h.Serializer.SerializeError(fmt.Errorf("empty command")), false
	}

	cmdName := strings.ToUpper(fmt.Sprintf("%v", args[0]))

	if cmdName == "EXIT" {
		return "", true
	}

	resp, cmdErr := h.dispatch(cmdName, args)
	if cmdErr != nil {
		return h.Serializer.SerializeError(cmdErr), false
	}
	return resp, false
}

func (h *CommandHandler) dispatch(cmdName string, args []interface{}) (string, error) {
	s := h.Serializer
	mem := h.Memory

	switch cmdName {
	case "PING":
		c := &Ping{}
		c.Base.Build(args)
		if err := c.Validate(); err != nil {
			return "", err
		}
		res, err := c.Execute(mem)
		if err != nil {
			return "", err
		}
		v := res.Value.(string)
		return s.SerializeString(&v, false), nil

	case "ECHO":
		c := &Echo{}
		c.Base.Build(args)
		if err := c.Validate(); err != nil {
			return "", err
		}
		res, err := c.Execute(mem)
		if err != nil {
			return "", err
		}
		v := res.Value.(string)
		return s.SerializeString(&v, true), nil

	case "SET":
		c := &Set{}
		c.Base.Build(args)
		if err := c.Validate(); err != nil {
			return "", err
		}
		res, err := c.Execute(mem)
		if err != nil {
			return "", err
		}
		if res == nil {
			return s.SerializeString(nil, true), nil
		}
		v := res.Value.(string)
		return s.SerializeString(&v, false), nil

	case "GET":
		c := &Get{}
		c.Base.Build(args)
		if err := c.Validate(); err != nil {
			return "", err
		}
		res, err := c.Execute(mem)
		if err != nil {
			return "", err
		}
		if res == nil {
			return s.SerializeString(nil, true), nil
		}
		if res.ValueType == core.ValueTypeNumber {
			return s.SerializeInt(res.Value.(int)), nil
		}
		v := res.Value.(string)
		return s.SerializeString(&v, true), nil

	case "EXISTS":
		c := &Exists{}
		c.Base.Build(args)
		if err := c.Validate(); err != nil {
			return "", err
		}
		res, err := c.Execute(mem)
		if err != nil {
			return "", err
		}
		return s.SerializeInt(res.Value.(int)), nil

	case "DEL":
		c := &Del{}
		c.Base.Build(args)
		if err := c.Validate(); err != nil {
			return "", err
		}
		res, err := c.Execute(mem)
		if err != nil {
			return "", err
		}
		return s.SerializeInt(res.Value.(int)), nil

	case "INCR":
		c := &Incr{}
		c.Base.Build(args)
		if err := c.Validate(); err != nil {
			return "", err
		}
		res, err := c.Execute(mem)
		if err != nil {
			return "", err
		}
		return s.SerializeInt(res.Value.(int)), nil

	case "DECR":
		c := &Decr{}
		c.Base.Build(args)
		if err := c.Validate(); err != nil {
			return "", err
		}
		res, err := c.Execute(mem)
		if err != nil {
			return "", err
		}
		return s.SerializeInt(res.Value.(int)), nil

	case "LPUSH":
		c := &Lpush{}
		c.Base.Build(args)
		if err := c.Validate(); err != nil {
			return "", err
		}
		res, err := c.Execute(mem)
		if err != nil {
			return "", err
		}
		return s.SerializeInt(res.Value.(int)), nil

	case "RPUSH":
		c := &Rpush{}
		c.Base.Build(args)
		if err := c.Validate(); err != nil {
			return "", err
		}
		res, err := c.Execute(mem)
		if err != nil {
			return "", err
		}
		return s.SerializeInt(res.Value.(int)), nil

	case "LRANGE":
		c := &Lrange{}
		c.Base.Build(args)
		if err := c.Validate(); err != nil {
			return "", err
		}
		res, err := c.Execute(mem)
		if err != nil {
			return "", err
		}
		list := res.Value.([]string)
		ifaces := make([]interface{}, len(list))
		for i, v := range list {
			ifaces[i] = v
		}
		return s.SerializeArray(ifaces), nil

	case "FLUSHALL":
		c := &FlushAll{}
		c.Base.Build(args)
		if err := c.Validate(); err != nil {
			return "", err
		}
		res, err := c.Execute(mem)
		if err != nil {
			return "", err
		}
		v := res.Value.(string)
		return s.SerializeString(&v, false), nil

	case "SAVE":
		c := &Save{}
		c.Base.Build(args)
		if err := c.Validate(); err != nil {
			return "", err
		}
		res, err := c.Execute(mem)
		if err != nil {
			return "", err
		}
		v := res.Value.(string)
		return s.SerializeString(&v, false), nil

	default:
		return "", core.NewUnknownCommandError("unknown command")
	}
}
