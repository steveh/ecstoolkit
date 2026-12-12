package cluster

import (
	"strconv"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSplitTaskDefinitionARN(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		resource     string
		wantFamily   string
		wantRevision int
		wantErr      error
		wantMsg      string
	}{
		{name: "splits family and revision", resource: "task-definition/web:12", wantFamily: "web", wantRevision: 12},
		{name: "reports a resource without a family", resource: "task-definition", wantErr: ErrInvalidTaskDefinition, wantMsg: "splitting resource"},
		{name: "reports a family without a revision", resource: "task-definition/web", wantErr: ErrInvalidTaskDefinition, wantMsg: "splitting family and revision"},
		{name: "reports a revision that is not a number", resource: "task-definition/web:latest", wantErr: strconv.ErrSyntax, wantMsg: "parsing revision"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			family, revision, err := splitTaskDefinitionARN(arn.ARN{Resource: tc.resource})

			require.ErrorIs(t, err, tc.wantErr)

			if tc.wantMsg != "" {
				require.ErrorContains(t, err, tc.wantMsg)
			}

			assert.Equal(t, tc.wantFamily, family)
			assert.Equal(t, tc.wantRevision, revision)
		})
	}
}
