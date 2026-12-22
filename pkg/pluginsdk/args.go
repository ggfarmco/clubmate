package pluginsdk

import (
	"encoding/json"
	"fmt"
)

func DecodeArgs(raw json.RawMessage, v any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, v)
}

func (c CommandRun) Decode(v any) error {
	if err := DecodeArgs(c.Args, v); err != nil {
		return fmt.Errorf("invalid args: %w", err)
	}
	return nil
}

func (c CommandRun) DecodeNamed(v any) error {
	if err := DecodeArgs(c.Args, v); err != nil {
		return fmt.Errorf("%s args: %w", c.ID, err)
	}
	return nil
}
