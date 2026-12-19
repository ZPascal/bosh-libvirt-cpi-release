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

func (vm VMImpl) Delete() error {
	err := vm.HaltIfRunning()
	if err != nil {
		return err
	}

	err = vm.driver.DestroyDomain(vm.cid.AsString())
	if err != nil && !vm.driver.IsMissingDomainErr(err) {
		return bosherr.WrapErrorf(err, "Destroying VM domain '%s'", vm.cid.AsString())
	}

	// libvirt closes the disks of a VirtualBox domain it undefines, but a VM
	// whose create failed before its domain was defined leaves its root disk
	// in VirtualBox's media registry, where it would keep the stemcell's VMDK
	// from being closed.
	if vm.domBuilder.DiskImageFormat() == "vmdk" {
		if err := driver.CloseVBoxMedium(vm.store.runner, vm.store.Path(vboxRootDiskName)); err != nil {
			vm.logger.Debug("VMImpl", "Not closing the root disk (already closed or never created): %s", err)
		}
	}

	return vm.store.Delete()
}

// vboxRootDiskName is the root disk of a VirtualBox VM in its store: a
// differencing image on the stemcell's VMDK (driver.CreateVBoxDiffImage).
const vboxRootDiskName = "root.vdi"
