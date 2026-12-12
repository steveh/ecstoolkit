package util_test

import (
	"math"
	"testing"

	"github.com/steveh/ecstoolkit/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSafeUint32(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		value   int64
		want    uint32
		wantErr error
	}{
		{name: "converts zero", value: 0, want: 0},
		{name: "converts the largest uint32", value: math.MaxUint32, want: math.MaxUint32},
		{name: "rejects a negative value", value: -1, wantErr: util.ErrNegativeValue},
		{name: "rejects a value above the uint32 range", value: math.MaxUint32 + 1, wantErr: util.ErrOverflow},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := util.SafeUint32(tc.value)

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestSafeInt32(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		value   int64
		want    int32
		wantErr error
	}{
		{name: "converts a negative value", value: -5, want: -5},
		{name: "converts the largest int32", value: math.MaxInt32, want: math.MaxInt32},
		{name: "rejects a value above the int32 range", value: math.MaxInt32 + 1, wantErr: util.ErrOverflow},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := util.SafeInt32(tc.value)

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.want, got)
		})
	}
}
