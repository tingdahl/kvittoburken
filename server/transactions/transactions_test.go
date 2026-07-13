package transactions

import (
	"testing"
)

func TestGetTransactionYear(t *testing.T) {
	tests := []struct {
		name     string
		id       int32
		expected int16
	}{
		{"Small ID (unpadded)", 2026, 2026},
		{"Short ID (1 digit sequence)", 20261, 2026},
		{"Standard padded 1", 20260001, 2026},
		{"Standard padded 11", 20260011, 2026},
		{"Standard padded 1234", 20261234, 2026},
		{"Extended padded 12345", 202612345, 2026},
		{"Long padded (5 digit sequence)", 202600001, 2026},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := getTransactionYear(tc.id)
			if result != tc.expected {
				t.Errorf("getTransactionYear(%d) = %d; want %d", tc.id, result, tc.expected)
			}
		})
	}
}

func TestGetTransactionNumber(t *testing.T) {
	tests := []struct {
		name     string
		id       int32
		expected int16
	}{
		{"Small ID (unpadded)", 2026, 0},
		{"Short ID (1 digit sequence)", 20261, 1},
		{"Standard padded 1", 20260001, 1},
		{"Standard padded 11", 20260011, 11},
		{"Standard padded 1234", 20261234, 1234},
		{"Extended padded 12345", 202612345, 12345},
		{"Long padded (5 digit sequence)", 202600001, 1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := getTransactionNumber(tc.id)
			if result != tc.expected {
				t.Errorf("getTransactionNumber(%d) = %d; want %d", tc.id, result, tc.expected)
			}
		})
	}
}

func TestGetTransactionID(t *testing.T) {
	tests := []struct {
		name     string
		year     int16
		number   int16
		expected int32
	}{
		{"Zero number", 2026, 0, 20260000},
		{"Number 1", 2026, 1, 20260001},
		{"Number 11", 2026, 11, 20260011},
		{"Number 1234", 2026, 1234, 20261234},
		{"Number 12345", 2026, 12345, 202612345},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := getTransactionID(tc.year, tc.number)
			if result != tc.expected {
				t.Errorf("getTransactionID(%d, %d) = %d; want %d", tc.year, tc.number, result, tc.expected)
			}
		})
	}
}
