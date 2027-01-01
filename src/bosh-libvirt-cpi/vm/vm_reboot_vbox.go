package vm

import (
	"time"

	bosherr "github.com/cloudfoundry/bosh-utils/errors"
	libvirt "libvirt.org/go/libvirt"
)

var (
	// How long a guest gets to power off before it is reset.
	vboxShutdownTimeout = 2 * time.Minute
	vboxPollInterval    = time.Second
)

// VirtualBox keeps a machine locked for a moment after it powers off.
const vboxStartAttempts = 20

// rebootVBox shuts the guest down and starts it again. VirtualBox's own reboot
// is a hard reset, which loses unwritten files and can leave the agent broken.
func (vm VMImpl) rebootVBox() error {
	vmID := vm.cid.AsString()
	state, err := vm.domainState()
	if err != nil {
		return err
	}

	switch state {
	case libvirt.DOMAIN_SHUTOFF, libvirt.DOMAIN_CRASHED:
		return vm.startVBox()
	case libvirt.DOMAIN_RUNNING:
	default:
		return vm.driver.RebootDomain(vmID)
	}

	if err := vm.driver.ShutdownDomain(vmID); err != nil {
		vm.logger.Warn("VMImpl", "Resetting VM '%s', which cannot be shut down: %s", vmID, err)
		return vm.driver.RebootDomain(vmID)
	}

	// The firmware and a hung guest ignore the power button.
	for deadline := time.Now().Add(vboxShutdownTimeout); time.Now().Before(deadline); time.Sleep(vboxPollInterval) {
		state, err := vm.domainState()
		if err != nil {
			return err
		}
		if state == libvirt.DOMAIN_SHUTOFF || state == libvirt.DOMAIN_CRASHED {
			return vm.startVBox()
		}
	}

	vm.logger.Warn("VMImpl", "Resetting VM '%s', which did not power off within %s", vmID, vboxShutdownTimeout)
	return vm.driver.RebootDomain(vmID)
}

func (vm VMImpl) startVBox() error {
	var err error
	for attempt := 0; attempt < vboxStartAttempts; attempt++ {
		if err = vm.Start(); err == nil {
			return nil
		}
		time.Sleep(vboxPollInterval)
	}
	return bosherr.WrapErrorf(err, "Starting VM '%s' again", vm.cid.AsString())
}
