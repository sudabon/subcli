package usage

import (
	"encoding/json"
	"testing"
)

func TestDecodeNumberPreservesZero(t *testing.T) {
	tests := []struct {
		input string
		want  float64
		valid bool
	}{
		{"0", 0, true},
		{"40.5", 40.5, true},
		{"100", 100, true},
		{"", 0, false},
		{"null", 0, false},
		{"-1", 0, false},
		{"101", 0, false},
		{`"5"`, 0, false},
	}
	for _, test := range tests {
		value, valid := decodeNumber(json.RawMessage(test.input), 100)
		if value != test.want || valid != test.valid {
			t.Errorf("decodeNumber(%q) = (%v, %v), want (%v, %v)", test.input, value, valid, test.want, test.valid)
		}
	}
}
