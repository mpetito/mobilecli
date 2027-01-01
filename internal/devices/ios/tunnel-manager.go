package ios

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	goios "github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/tunnel"
	"github.com/mobile-next/mobilecli/internal/utils"
	log "github.com/sirupsen/logrus"
)

var ErrTunnelAlreadyRunning = errors.New("tunnel is already running")

type TunnelManager struct {
	udid         string
	tunnelMgr    *tunnel.TunnelManager
	tunnelCancel context.CancelFunc
	tunnelMutex  sync.Mutex
	updateCtx    context.Context
}

// GetTunnelManager returns the underlying go-ios tunnel manager
func (tm *TunnelManager) GetTunnelManager() *tunnel.TunnelManager {
	return tm.tunnelMgr
}

// tunnelPortsPerDevice is how far apart two devices' base ports are. go-ios takes the next
// port after the base for every tunnel it starts or retries and never goes back, so a device
// whose tunnel has been started this many times moves on to its neighbour's ports. A port
// taken there costs that one start, which go-ios retries on the next port.
const tunnelPortsPerDevice = 20

const maxPort = 65535

var (
	tunnelSlots      = map[string]int{}
	tunnelSlotsMutex sync.Mutex
)

// tunnelBasePort returns the device's own base port for its userspace tunnel listeners.
// It stays the same for a device, however often the device is listed. Base ports are not
// handed back, so it fails once the daemon has seen more devices than fit below maxPort:
// 271 with go-ios's default port.
func tunnelBasePort(udid string) (int, error) {
	tunnelSlotsMutex.Lock()
	defer tunnelSlotsMutex.Unlock()

	slot, known := tunnelSlots[udid]
	if !known {
		slot = len(tunnelSlots)
	}
	base := goios.HttpApiPort() + slot*tunnelPortsPerDevice
	if base+tunnelPortsPerDevice > maxPort {
		return 0, fmt.Errorf("no tunnel ports left for device %s: its ports would start at %d", udid, base)
	}
	tunnelSlots[udid] = slot
	return base, nil
}

func NewTunnelManager(udid string) (*TunnelManager, error) {
	// Create secure subdirectory for pair records
	dir := filepath.Join(os.TempDir(), "mobilecli-pairrecords")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("failed to create pair records directory: %w", err)
	}

	pm, err := tunnel.NewPairRecordManager(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to create pair record manager: %w", err)
	}

	basePort, err := tunnelBasePort(udid)
	if err != nil {
		return nil, err
	}

	// userspace TUN, bound to this device. An unfiltered manager opens a tunnel to every
	// connected device, so two of them compete for the same ports and the same devices.
	tunnelMgr := tunnel.NewTunnelManagerForDevice(pm, true, udid, basePort)

	return &TunnelManager{
		udid:      udid,
		tunnelMgr: tunnelMgr,
	}, nil
}

func (tm *TunnelManager) StartTunnel() error {
	return tm.StartTunnelWithCallback(nil)
}

func (tm *TunnelManager) StartTunnelWithCallback(onProcessDied func(error)) error {
	tm.tunnelMutex.Lock()
	defer tm.tunnelMutex.Unlock()

	if tm.updateCtx != nil {
		return ErrTunnelAlreadyRunning
	}

	ctx, cancel := context.WithCancel(context.Background())
	tm.tunnelCancel = cancel
	tm.updateCtx = ctx

	// Start the tunnel manager update loop for this device
	go func() {
		defer func() {
			tm.tunnelMutex.Lock()
			tm.updateCtx = nil
			tm.tunnelCancel = nil
			tm.tunnelMutex.Unlock()
		}()

		// Initial tunnel update to start tunnels for connected devices
		err := tm.tunnelMgr.UpdateTunnels(ctx)
		if err != nil {
			log.WithError(err).Warn("Failed to update tunnels initially")
			if onProcessDied != nil {
				onProcessDied(fmt.Errorf("tunnel manager failed to start: %w", err))
			}
			return
		}

		utils.Verbose("Tunnel manager started for device %s", tm.udid)

		// Keep updating tunnels periodically to handle device connects/disconnects
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				err := tm.tunnelMgr.UpdateTunnels(ctx)
				if err != nil {
					log.WithError(err).Debug("Failed to update tunnels")
				}
			}
		}
	}()

	return nil
}

func (tm *TunnelManager) IsTunnelRunning() bool {
	tm.tunnelMutex.Lock()
	defer tm.tunnelMutex.Unlock()
	return tm.updateCtx != nil
}

func (tm *TunnelManager) StopTunnel() error {
	tm.tunnelMutex.Lock()
	defer tm.tunnelMutex.Unlock()

	if tm.updateCtx == nil {
		return fmt.Errorf("no tunnel process running")
	}

	// Cancel the update loop
	if tm.tunnelCancel != nil {
		tm.tunnelCancel()
	}

	// Close the tunnel manager to clean up all tunnels
	err := tm.tunnelMgr.Close()
	if err != nil {
		utils.Verbose("Error closing tunnel manager: %v", err)
	}

	utils.Verbose("Stopping tunnel manager for device %s", tm.udid)
	tm.updateCtx = nil
	tm.tunnelCancel = nil

	return err
}

// GetTunnelInfo returns tunnel information for the specific device
func (tm *TunnelManager) GetTunnelInfo() (*tunnel.Tunnel, error) {
	tunnels, err := tm.tunnelMgr.ListTunnels()
	if err != nil {
		return nil, fmt.Errorf("failed to list tunnels: %w", err)
	}

	// Find tunnel for this device
	for _, t := range tunnels {
		if t.Udid == tm.udid {
			return &t, nil
		}
	}

	return nil, fmt.Errorf("tunnel not found for device %s", tm.udid)
}
