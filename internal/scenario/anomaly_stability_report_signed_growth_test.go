package scenario

import "testing"

func TestAnomalyStabilityResourceMIBPreservesNegativeGrowth(t *testing.T) {
	if got := anomalyStabilityResourceMIB(int64(-2) * 1024 * 1024); got != -2 {
		t.Fatalf("anomalyStabilityResourceMIB(-2MiB) = %v, want -2", got)
	}
}
