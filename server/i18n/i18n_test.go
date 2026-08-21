package i18n

import (
	"testing"
)

func TestT(t *testing.T) {
	tests := []struct {
		name     string
		key      MessageKey
		args     []any
		expected string
	}{
		{
			name:     "Cancel transaction formatting",
			key:      MsgCancelTransaction,
			args:     []any{int32(20260001)},
			expected: "Makulering av verifikation 20260001",
		},
		{
			name:     "Initial balance string",
			key:      MsgInitialBalance,
			args:     nil,
			expected: "Ingående balans",
		},
		{
			name:     "Unknown key fallback",
			key:      "UNKNOWN_KEY",
			args:     nil,
			expected: "UNKNOWN_KEY",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := T(tc.key, tc.args...)
			if result != tc.expected {
				t.Errorf("T(%s, %v) = %q; want %q", tc.key, tc.args, result, tc.expected)
			}
		})
	}
}
