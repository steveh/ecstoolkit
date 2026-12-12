package cluster

import (
	"math"
	"testing"

	"github.com/steveh/ecstoolkit/log"
	"github.com/steveh/ecstoolkit/util"
	"github.com/stretchr/testify/require"
)

func TestScaleRejectsASizeAboveTheInt32Range(t *testing.T) {
	t.Parallel()

	// No AWS clients: the size is rejected before any call.
	c := &Cluster{logger: log.NewMockLog()}

	err := c.Scale(t.Context(), "web", &ScaleOptions{Size: math.MaxInt32 + 1})

	require.ErrorIs(t, err, ErrInvalidOption)
	require.ErrorIs(t, err, util.ErrOverflow)
}
