package calc

import "testing"

func TestCalculatorAndUnits(t *testing.T) {
	cases := []struct {
		expr string
		want string
	}{
		{"(128 + 64) * 3", "576"},
		{"2 ^ 10", "1024"},
		{"sqrt(144) + abs(-8)", "20"},
		{"0xFF << 4", "4080"},
		{"0xFF xor 0x0F", "240"},
		{"0b1010 | 0b0101", "15"},
		{"20% of 450", "90"},
		{"200 + 15%", "230"},
		{"4096 mib to gib", "4 GiB"},
		{"100 c to f", "212 °F"},
		{"= 42", "42"},
	}

	for _, tc := range cases {
		res, ok := Evaluate(tc.expr)
		if !ok {
			t.Fatalf("Evaluate(%q) failed unexpectedly", tc.expr)
		}
		if res.Primary != tc.want {
			t.Fatalf("Evaluate(%q) = %q, want %q", tc.expr, res.Primary, tc.want)
		}
	}

	if _, ok := Evaluate("10 / 0"); ok {
		t.Fatalf("expected division by zero to return ok=false")
	}
	if _, ok := Evaluate("2026-12-27"); ok {
		t.Fatalf("expected ISO date string not to be treated as subtraction")
	}
}
