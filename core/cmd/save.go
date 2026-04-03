package cmd

import (
	"encoding/json"
	"os"
	"strings"
	"sync"

	"github.com/rxrav/ezcache-go/core"
)

type Save struct{ Base BaseCommand }

func (c *Save) Build(args []interface{}) Command {
	c.Base.Build(args)
	return c
}

func (c *Save) Validate() error {
	if !strings.EqualFold(c.Base.Cmd, "SAVE") {
		return core.NewValidationError("Not correct use of 'save' command!")
	}
	if len(c.Base.Args) != 0 {
		return core.NewValidationError("Doesn't need additional args, only run 'save'")
	}
	return nil
}

func (c *Save) Execute(mem *core.Memory) (*core.ValueWrapper, error) {
	// Single read-lock to capture both snapshots atomically.
	memSnap, expSnap := mem.SnapshotBoth()

	// Marshal both snapshots concurrently — they are independent byte slices.
	var (
		memData []byte
		expData []byte
		memErr  error
		expErr  error
		wg      sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		memData, memErr = json.Marshal(memSnap)
	}()
	go func() {
		defer wg.Done()
		expData, expErr = json.Marshal(expSnap)
	}()
	wg.Wait()

	if memErr != nil {
		return nil, memErr
	}
	if expErr != nil {
		return nil, expErr
	}

	content := string(memData) + core.Separator + string(expData)
	if err := os.WriteFile(core.DatFileNameAtCurrPath, []byte(content), 0644); err != nil {
		return nil, err
	}
	return &core.ValueWrapper{Value: "OK", ValueType: core.ValueTypeString}, nil
}
