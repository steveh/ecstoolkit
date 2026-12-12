package executor

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestShellCommand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		command []string
		want    string
	}{
		{name: "leaves the program unquoted", command: []string{"bash"}, want: "bash"},
		{name: "quotes each argument", command: []string{"rails", "runner", "puts 1"}, want: "rails 'runner' 'puts 1'"},
		{name: "escapes single quotes in an argument", command: []string{"echo", "it's"}, want: `echo 'it'\''s'`},
		{name: "returns an empty string for no command", command: nil, want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, shellCommand(tc.command))
		})
	}
}
