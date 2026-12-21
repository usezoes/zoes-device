package tools

import (
	"context"
	"encoding/json"
)

// shutdown is put to the guard without opening the device, which would start one that is off.
func (t *toolset) shutdown(ctx context.Context, args json.RawMessage) (any, error) {
	id, err := t.named(ctx, args)
	if err != nil {
		return nil, err
	}
	if t.guard != nil {
		during, done, err := t.guard(ctx, id, "Turning it off")
		if err != nil {
			return nil, err
		}
		err = t.h.Shutdown(during, id)
		done(err)
		return "Turned off", err
	}
	return "Turned off", t.h.Shutdown(ctx, id)
}
