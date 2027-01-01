package vm_test

import (
	"errors"
	"time"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"
	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"
	libvirt "libvirt.org/go/libvirt"

	"bosh-libvirt-cpi/driver"
	driverfakes "bosh-libvirt-cpi/driver/fakes"
	"bosh-libvirt-cpi/vm"
)

// powerDriver fakes a domain with a power button.
type powerDriver struct {
	*driverfakes.FakeDriver

	state         libvirt.DomainState
	ignoresButton bool
	shutdownErr   error
	offState      libvirt.DomainState
	startFailures int
	calls         []string
}

func (d *powerDriver) LookupDomain(string) (driver.Domain, error) {
	return &driverfakes.FakeDomain{GetStateState: int(d.state)}, nil
}

func (d *powerDriver) ShutdownDomain(string) error {
	d.calls = append(d.calls, "shutdown")
	if d.shutdownErr == nil && !d.ignoresButton {
		d.state = d.offState
	}
	return d.shutdownErr
}

func (d *powerDriver) StartDomain(string) error {
	d.calls = append(d.calls, "start")
	if d.startFailures > 0 {
		d.startFailures--
		return errors.New("the machine is locked")
	}
	return nil
}

func (d *powerDriver) RebootDomain(string) error {
	d.calls = append(d.calls, "reset")
	return nil
}

var _ = Describe("Rebooting a VirtualBox VM", func() {
	var (
		drv     *powerDriver
		restore func()
	)

	BeforeEach(func() {
		drv = &powerDriver{FakeDriver: &driverfakes.FakeDriver{}, state: libvirt.DOMAIN_RUNNING, offState: libvirt.DOMAIN_SHUTOFF}
		restore = vm.SetVBoxRebootTiming(20*time.Millisecond, time.Millisecond)
	})

	AfterEach(func() { restore() })

	reboot := func(format string) error {
		logger := boshlog.NewLogger(boshlog.LevelNone)
		builder := &driverfakes.FakeDomainBuilder{DiskImageFormatResult: format}
		return vm.NewVMImpl(apiv1.NewVMCID("vm-1"), vm.NewStore("/store/vms/vm-1", &driverfakes.FakeRunner{}),
			apiv1.NewStemcellAPIVersion(&stubCallContext{version: 2}), drv, builder, logger).Reboot()
	}

	It("shuts the guest down cleanly and starts it again", func() {
		Expect(reboot("vmdk")).To(Succeed())
		Expect(drv.calls).To(Equal([]string{"shutdown", "start"}))
	})

	It("starts a VM that aborted while shutting down", func() {
		drv.offState = libvirt.DOMAIN_CRASHED
		Expect(reboot("vmdk")).To(Succeed())
		Expect(drv.calls).To(Equal([]string{"shutdown", "start"}))
	})

	It("resets a guest that does not power off", func() {
		drv.ignoresButton = true
		Expect(reboot("vmdk")).To(Succeed())
		Expect(drv.calls).To(Equal([]string{"shutdown", "reset"}))
	})

	It("resets a guest that cannot be asked to shut down", func() {
		drv.shutdownErr = errors.New("no ACPI")
		Expect(reboot("vmdk")).To(Succeed())
		Expect(drv.calls).To(Equal([]string{"shutdown", "reset"}))
	})

	It("starts a VM that is off", func() {
		drv.state = libvirt.DOMAIN_SHUTOFF
		Expect(reboot("vmdk")).To(Succeed())
		Expect(drv.calls).To(Equal([]string{"start"}))
	})

	It("retries starting while VirtualBox still holds the machine", func() {
		drv.startFailures = 2
		Expect(reboot("vmdk")).To(Succeed())
		Expect(drv.calls).To(Equal([]string{"shutdown", "start", "start", "start"}))
	})

	It("reports a VM that will not start", func() {
		drv.startFailures = 1000
		Expect(reboot("vmdk")).To(MatchError(ContainSubstring("locked")))
	})

	It("leaves rebooting to libvirt on other backends", func() {
		Expect(reboot("qcow2")).To(Succeed())
		Expect(drv.calls).To(Equal([]string{"reset"}))
	})
})
