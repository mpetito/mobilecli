package ios

import "testing"

func TestTunnelBasePortIsPerDeviceAndStable(t *testing.T) {
	first := tunnelBasePort("device-a")
	second := tunnelBasePort("device-b")

	if diff := second - first; diff < tunnelPortsPerDevice {
		t.Fatalf("devices are %d ports apart, want at least %d", diff, tunnelPortsPerDevice)
	}
	if again := tunnelBasePort("device-a"); again != first {
		t.Fatalf("base port moved from %d to %d on a second listing", first, again)
	}
}
