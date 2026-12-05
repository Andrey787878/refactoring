package retake_test

import (
	"testing"

	"github.com/MaximaRasskazov/Academic-debt-system/backend/internal/domain/retake"
)

func TestParseKindAndMinimumTeachers(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    retake.Kind
		minimum int32
		valid   bool
	}{
		{name: "regular", input: "regular", want: retake.Regular, minimum: retake.MinRegularTeachers, valid: true},
		{name: "commission", input: "commission", want: retake.Commission, minimum: retake.MinCommissionTeachers, valid: true},
		{name: "unknown", input: "other"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, valid := retake.ParseKind(tt.input)
			if valid != tt.valid || got != tt.want {
				t.Fatalf("ParseKind(%q) = (%q, %t), want (%q, %t)", tt.input, got, valid, tt.want, tt.valid)
			}
			if got.MinimumTeachers() != tt.minimum {
				t.Fatalf("MinimumTeachers() = %d, want %d", got.MinimumTeachers(), tt.minimum)
			}
		})
	}
}
