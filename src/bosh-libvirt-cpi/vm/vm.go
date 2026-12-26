package vm

import (
	"encoding/json"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	bosherr "github.com/cloudfoundry/bosh-utils/errors"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"

	"bosh-libvirt-cpi/driver"
)

// VMImpl is the concrete VM implementation backed by a libvirt domain.
type VMImpl struct {
	cid   apiv1.VMCID
	store Store

	stemcellAPIVersion apiv1.StemcellAPIVersion

	driver     driver.Driver
	domBuilder driver.DomainBuilder
	logger     boshlog.Logger
}

// NewVMImpl returns a VMImpl for the given CID.
func NewVMImpl(
	cid apiv1.VMCID,
	store Store,
	stemcellAPIVersion apiv1.StemcellAPIVersion,
	driver driver.Driver,
	domBuilder driver.DomainBuilder,
	logger boshlog.Logger,
) VMImpl {
	return VMImpl{
		cid:                cid,
		store:              store,
		stemcellAPIVersion: stemcellAPIVersion,
		driver:             driver,
		domBuilder:         domBuilder,
		logger:             logger,
	}
}

func (vm VMImpl) ID() apiv1.VMCID { return vm.cid }

func (vm VMImpl) SetProps(props VMProps) error {
	err := vm.driver.UpdateDomainMemory(vm.cid.AsString(), props.Memory)
	if err != nil {
		return bosherr.WrapError(err, "Updating domain memory")
	}

	err = vm.driver.UpdateDomainCPUs(vm.cid.AsString(), props.CPUs)
	if err != nil {
		return bosherr.WrapError(err, "Updating domain CPUs")
	}

	return nil
}

func (vm VMImpl) SetMetadata(meta apiv1.VMMeta) error {
	bytes, err := json.Marshal(meta)
	if err != nil {
		return bosherr.WrapError(err, "Marshaling VM metadata")
	}

	err = vm.store.Put("metadata.json", bytes)
	if err != nil {
		return bosherr.WrapError(err, "Saving VM metadata")
	}

	return nil
}

func (vm VMImpl) ConfigureNICs(networks apiv1.Networks) error {
	// libvirt domain XML already configures the NIC at definition time.
	// No-op here; agent receives network configuration via env.
	return nil
}

// vmdkRootDiskName is the file name of a VirtualBox VM's clone of the stemcell disk.
const vmdkRootDiskName = "root.vmdk"

func (vm VMImpl) Delete() error {
	err := vm.HaltIfRunning()
	if err != nil {
		return err
	}

	err = vm.driver.DestroyDomain(vm.cid.AsString())
	if err != nil && !vm.driver.IsMissingDomainErr(err) {
		return bosherr.WrapErrorf(err, "Destroying VM domain '%s'", vm.cid.AsString())
	}

	if vm.domBuilder.DiskImageFormat() == "vmdk" {
		// VirtualBox keeps the clone in its media registry after the domain is
		// gone. This fails harmlessly if the clone was never made.
		_, _, _ = vm.store.runner.Execute("VBoxManage", "closemedium", "disk", vm.store.Path(vmdkRootDiskName))
	}

	return vm.store.Delete()
}
