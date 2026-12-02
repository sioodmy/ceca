package outputs

import "testing"

func TestSinkLineRegexMatchesWpctlOutput(t *testing.T) {
	samples := []struct {
		line   string
		active bool
		id     string
		name   string
	}{
		{" │      61. Built-in Audio Stereo               [vol: 0.60]", false, "61", "Built-in Audio Stereo"},
		{" │  *  117. WH-1000XM5                          [vol: 0.43]", true, "117", "WH-1000XM5"},
		{" │      63. Built-in Audio Headphones           [vol: 1.00]", false, "63", "Built-in Audio Headphones"},
	}

	for _, tc := range samples {
		m := sinkLineRegex.FindStringSubmatch(tc.line)
		if len(m) != 4 {
			t.Fatalf("regex failed to match %q", tc.line)
		}
		if (m[1] == "*") != tc.active || m[2] != tc.id || m[3] != tc.name {
			t.Fatalf("mismatch for %q: got active=%v id=%q name=%q", tc.line, m[1] == "*", m[2], m[3])
		}
	}
}
