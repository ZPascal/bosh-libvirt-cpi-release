package vm

import (
	bosherr "github.com/cloudfoundry/bosh-utils/errors"
	libvirt "libvirt.org/go/libvirt"
)

func (vm VMImpl) Exists() (bool, error) {
	_, err := vm.driver.LookupDomain(vm.cid.AsString())
	if err != nil {
		if vm.driver.IsMissingDomainErr(err) {
			return false, nil
		}
		return false, bosherr.WrapErrorf(err, "Looking up domain '%s'", vm.cid.AsString())
	}
	return true, nil
}

func (vm VMImpl) Start() error {
	return vm.driver.StartDomain(vm.cid.AsString())
}

func (vm VMImpl) Reboot() error {
	if vm.domBuilder.DiskImageFormat() == "vmdk" {
		return vm.rebootVBox()
	}
	return vm.driver.RebootDomain(vm.cid.AsString())
}

func (vm VMImpl) HaltIfRunning() error {
	running, err := vm.IsRunning()
	if err != nil {
		return err
	}

	if running {
		return vm.driver.ShutdownDomain(vm.cid.AsString())
	}
	return nil
}

func (vm VMImpl) IsRunning() (bool, error) {
	state, err := vm.domainState()
	if err != nil {
		return false, err
	}

	return state == libvirt.DOMAIN_RUNNING, nil
}

// domainState returns the domain's state; a missing domain has none
// (DOMAIN_NOSTATE).
func (vm VMImpl) domainState() (libvirt.DomainState, error) {
	dom, err := vm.driver.LookupDomain(vm.cid.AsString())
	if err != nil {
		if vm.driver.IsMissingDomainErr(err) {
			return libvirt.DOMAIN_NOSTATE, nil
		}
		return libvirt.DOMAIN_NOSTATE, bosherr.WrapErrorf(err, "Looking up domain '%s'", vm.cid.AsString())
	}

	state, _, err := dom.GetState()
	if err != nil {
		return libvirt.DOMAIN_NOSTATE, bosherr.WrapErrorf(err, "Getting domain state '%s'", vm.cid.AsString())
	}

	return libvirt.DomainState(state), nil
}
