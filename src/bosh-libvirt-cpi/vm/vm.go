package vm

import (
	"encoding/json"
	"path/filepath"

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

	// completeSettings, if set, extends the agent env written to the settings ISO.
	completeSettings func([]byte) []byte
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

const (
	// vmdkRootDiskName is the file name of a VirtualBox VM's clone of the stemcell disk.
	vmdkRootDiskName = "root.vmdk"
	// settingsISOName is the file name of the ISO holding the agent env.
	settingsISOName = "env.iso"
	// vboxEphemeralHint is the SCSI target of the ephemeral disk in a VirtualBox VM.
	vboxEphemeralHint = "1"
)

func (vm VMImpl) Delete() error {
	err := vm.HaltIfRunning()
	if err != nil {
		return err
	}

	err = vm.driver.DestroyDomain(vm.cid.AsString())
	if err != nil && !vm.driver.IsMissingDomainErr(err) {
		return bosherr.WrapErrorf(err, "Destroying VM domain '%s'", vm.cid.AsString())
	}

	err = vm.releaseDisks()
	if err != nil {
		return err
	}

	if vm.domBuilder.DiskImageFormat() == "vmdk" {
		// VirtualBox keeps the clone and the ISO in its media registry after the
		// domain is gone. This fails harmlessly if they were never made.
		vm.closeMedium("disk", vm.store.Path(vmdkRootDiskName))
		vm.closeMedium("dvd", vm.store.Path(settingsISOName))
	}

	return vm.store.Delete()
}

func (vm VMImpl) closeMedium(kind, path string) {
	_, _, _ = vm.store.runner.Execute("VBoxManage", "closemedium", kind, path)
}

// releaseDisks removes the disks that live only as long as the VM. Persistent
// disks are left to delete_disk, but VirtualBox has to forget them: it keeps
// media in its registry after the domain that used them is gone.
func (vm VMImpl) releaseDisks() error {
	vbox := vm.domBuilder.DiskImageFormat() == "vmdk"
	records := diskAttachmentRecords{vm.store}
	ids, err := records.List()
	if err != nil {
		return err
	}

	for _, id := range ids {
		rec, err := records.Get(id)
		if err != nil {
			return err
		}
		if vbox {
			vm.closeMedium("disk", rec.Path)
		}
		// A disk lives in a directory named after it; never remove anything else.
		dir := filepath.Dir(rec.Path)
		if !rec.Ephemeral || filepath.Base(dir) != id.AsString() {
			continue
		}
		if _, _, err := vm.store.runner.Execute("rm", "-rf", dir); err != nil {
			return bosherr.WrapErrorf(err, "Deleting ephemeral disk '%s'", id.AsString())
		}
	}

	return nil
}
