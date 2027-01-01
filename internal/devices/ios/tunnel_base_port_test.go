package ios

import (
	"strconv"
	"testing"
)

func TestTunnelBasePortIsPerDeviceAndStable(t *testing.T) {
	tunnelSlots = map[string]int{}
	t.Setenv("GO_IOS_AGENT_PORT", "")

	first, err := tunnelBasePort("device-a")
	if err != nil {
		t.Fatal(err)
	}
	second, err := tunnelBasePort("device-b")
	if err != nil {
		t.Fatal(err)
	}

	if diff := second - first; diff < tunnelPortsPerDevice {
		t.Fatalf("devices are %d ports apart, want at least %d", diff, tunnelPortsPerDevice)
	}
	again, err := tunnelBasePort("device-a")
	if err != nil {
		t.Fatal(err)
	}
	if again != first {
		t.Fatalf("base port moved from %d to %d on a second listing", first, again)
	}
}

func TestTunnelBasePortFailsWhenPortsRunOut(t *testing.T) {
	tunnelSlots = map[string]int{}
	// room for exactly two devices
	t.Setenv("GO_IOS_AGENT_PORT", strconv.Itoa(maxPort-2*tunnelPortsPerDevice))

	for _, udid := range []string{"device-a", "device-b"} {
		base, err := tunnelBasePort(udid)
		if err != nil {
			t.Fatal(err)
		}
		if last := base + tunnelPortsPerDevice; last > maxPort {
			t.Fatalf("%s got ports up to %d, above %d", udid, last, maxPort)
		}
	}

	if base, err := tunnelBasePort("device-c"); err == nil {
		t.Fatalf("a third device got base port %d, want an error", base)
	}
	if _, err := tunnelBasePort("device-a"); err != nil {
		t.Fatalf("a known device lost its ports: %v", err)
	}
}
