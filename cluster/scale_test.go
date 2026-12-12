package cluster

import (
	"log/slog"
	"math"
	"testing"

	"github.com/steveh/ecstoolkit/internal/util"
	"github.com/stretchr/testify/require"
)

func TestScaleRejectsASizeAboveTheInt32Range(t *testing.T) {
	t.Parallel()

	// No AWS clients: the size is rejected before any call.
	c := &Cluster{logger: slog.New(slog.DiscardHandler)}

	err := c.Scale(t.Context(), "web", &ScaleOptions{Size: math.MaxInt32 + 1})

	require.ErrorIs(t, err, ErrInvalidOption)
	require.ErrorIs(t, err, util.ErrOverflow)
}
