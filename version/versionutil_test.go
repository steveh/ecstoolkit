package version

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompareWhenVersionsAreSame(t *testing.T) {
	t.Parallel()

	thisVersion, err := NewVersion("2.3.617.9")
	require.NoError(t, err)

	otherVersion, err := NewVersion("2.3.617.9")
	require.NoError(t, err)

	actual, err := thisVersion.compare(otherVersion)
	require.NoError(t, err)
	assert.Equal(t, 0, actual)
}

func TestCompareWhenThisVersionIsGreaterThanOtherVersion(t *testing.T) {
	t.Parallel()

	thisVersion, err := NewVersion("2.3.617.9")
	require.NoError(t, err)

	otherVersion, err := NewVersion("2.3.56.9")
	require.NoError(t, err)

	actual, err := thisVersion.compare(otherVersion)
	require.NoError(t, err)
	assert.Equal(t, 1, actual)
}

func TestCompareWhenThisVersionIsLesserThanOtherVersion(t *testing.T) {
	t.Parallel()

	thisVersion, err := NewVersion("2.3.617.9")
	require.NoError(t, err)

	otherVersion, err := NewVersion("2.10.763.9")
	require.NoError(t, err)

	actual, err := thisVersion.compare(otherVersion)
	require.NoError(t, err)
	assert.Equal(t, -1, actual)
}

func TestCompareWhenVersionsLengthMismatch(t *testing.T) {
	t.Parallel()

	thisVersion, err := NewVersion("2.3.56.0")
	require.NoError(t, err)

	otherVersion, err := NewVersion("2.5.45")
	require.NoError(t, err)

	_, err = thisVersion.compare(otherVersion)
	require.Error(t, err)
}

func TestCompareWhenAVersionIsNotNumeric(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		this  string
		other string
	}{
		{name: "this version", this: "2.x.1", other: "2.3.1"},
		{name: "other version", this: "2.3.1", other: "2.x.1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			thisVersion, err := NewVersion(tc.this)
			require.NoError(t, err)

			otherVersion, err := NewVersion(tc.other)
			require.NoError(t, err)

			_, err = thisVersion.compare(otherVersion)
			require.ErrorIs(t, err, strconv.ErrSyntax)
		})
	}
}

func TestNewVersion(t *testing.T) {
	t.Parallel()

	version, err := NewVersion("2.3.525.0")
	require.NoError(t, err)
	assert.Equal(t, []string{"2", "3", "525", "0"}, version.version)
}

func TestNewVersionWhenGivenVersionIsEmptyString(t *testing.T) {
	t.Parallel()

	_, err := NewVersion("")
	require.Error(t, err)
}
