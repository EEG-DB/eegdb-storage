package edffixture

import "testing"

func TestAutomaticWindowUsesUntrimmedSourceHeader(t *testing.T) {
	for _, tc := range []struct {
		signals int
		seconds float64
		want    uint32
	}{{64, 1615, 60000}, {24, 7339, 30000}, {35, 2625, 60000}, {8, 135, 30000}, {32, 59, 30000}, {32, 60, 60000}, {8, 10, 10000}} {
		recording := &Recording{SourceSignals: tc.signals, SourceSeconds: tc.seconds, Seconds: 1}
		if got := recording.AutomaticWindowDurationMs(); got != tc.want {
			t.Fatalf("signals=%d source=%g capped=%g got=%d want=%d", tc.signals, tc.seconds, recording.Seconds, got, tc.want)
		}
	}
}
