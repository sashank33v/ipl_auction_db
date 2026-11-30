package auction

import "testing"

func TestBidLimits(t *testing.T) {
	for _, tc := range []struct{ current, minimum, increment string }{
		{"0.30", "0.35", "0.05"}, {"0.45", "0.50", "0.05"}, {"0.95", "1.00", "0.05"}, {"0.99", "1.04", "0.05"},
		{"1.00", "1.10", "0.10"}, {"2", "2.10", "0.10"}, {"4.90", "5.00", "0.10"}, {"4.99", "5.09", "0.10"},
		{"5.00", "5.25", "0.25"}, {"6.03", "6.28", "0.25"}, {"20.00", "20.25", "0.25"},
	} {
		t.Run(tc.current, func(t *testing.T) {
			min, inc, err := BidLimits("0.30", &tc.current)
			if err != nil || min != tc.minimum || inc != tc.increment {
				t.Fatalf("got %s %s %v; want %s %s", min, inc, err, tc.minimum, tc.increment)
			}
		})
	}
	for _, base := range []string{"0.30", "0.50", "2.00"} {
		min, _, err := BidLimits(base, nil)
		if err != nil || min != base {
			t.Fatalf("opening %s: %s %v", base, min, err)
		}
	}
	for _, bad := range []string{"", "-1", "0", "1.001", "1e2", "1/2", "NaN"} {
		if _, _, err := BidLimits("0.30", &bad); err == nil {
			t.Fatalf("accepted invalid %q", bad)
		}
	}
}
