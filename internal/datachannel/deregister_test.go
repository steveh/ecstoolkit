package datachannel

import (
	"context"
	"reflect"
	"testing"

	"github.com/steveh/ecstoolkit/internal/message"
	"github.com/stretchr/testify/assert"
)

func TestDeregisterOutputStreamHandler(t *testing.T) {
	t.Parallel()

	// Separate function literals, so each has its own code pointer.
	first := func(context.Context, message.ClientMessage) (bool, error) { return true, nil }
	second := func(context.Context, message.ClientMessage) (bool, error) { return false, nil }
	third := func(context.Context, message.ClientMessage) (bool, error) { return true, errMock }
	unregistered := func(context.Context, message.ClientMessage) (bool, error) { return false, errMock }

	pointers := func(handlers []OutputStreamDataMessageHandler) []uintptr {
		out := make([]uintptr, 0, len(handlers))
		for _, h := range handlers {
			out = append(out, reflect.ValueOf(h).Pointer())
		}

		return out
	}

	t.Run("removes only the given handler", func(t *testing.T) {
		t.Parallel()

		c := &DataChannel{outputStreamHandlers: []OutputStreamDataMessageHandler{first, second, third}}

		c.deregisterOutputStreamHandler(second)

		assert.Equal(t, pointers([]OutputStreamDataMessageHandler{first, third}), pointers(c.outputStreamHandlers))
	})

	t.Run("leaves the handlers unchanged for a handler that is not registered", func(t *testing.T) {
		t.Parallel()

		c := &DataChannel{outputStreamHandlers: []OutputStreamDataMessageHandler{first, second, third}}

		c.deregisterOutputStreamHandler(unregistered)

		assert.Equal(t, pointers([]OutputStreamDataMessageHandler{first, second, third}), pointers(c.outputStreamHandlers))
	})
}
