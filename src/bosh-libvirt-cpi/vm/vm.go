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

	// completeSettings, if set, adds to the env written to the settings ISO.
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
	vmdkRootDiskName  = "root.vmdk"
	settingsISOName   = "env.iso"
	vboxEphemeralHint = "1" // SCSI target of the ephemeral disk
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
		// VirtualBox still has these registered. Fails harmlessly if they don't exist.
		vm.closeMedium("disk", vm.store.Path(vmdkRootDiskName))
		vm.closeMedium("dvd", vm.store.Path(settingsISOName))
	}

	return vm.store.Delete()
}

func (vm VMImpl) closeMedium(kind, path string) {
	_, _, _ = vm.store.runner.Execute("VBoxManage", "closemedium", kind, path)
}

// releaseDisks deletes the VM's ephemeral disks. Persistent disks stay, but
// VirtualBox has to forget them.
func (vm VMImpl) releaseDisks() error {
	vbox := vm.domBuilder.DiskImageFormat() == "vmdk"
	records := diskAttachmentRecords{vm.store}
	ids, err := records.List()
	if err != nil {
		return err
	}

	for _, id := range ids {
		raw, err := vm.store.Get(id.AsString() + diskAttachmentRecordsSuffix)
		if err != nil {
			return bosherr.WrapError(err, "Getting disk attachment")
		}
		// A half-written record must not make the VM impossible to delete.
		var rec diskAttachmentRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			vm.logger.Warn("VMImpl", "Ignoring unreadable attachment record of disk '%s': %s", id.AsString(), err)
			continue
		}
		if vbox {
			vm.closeMedium("disk", rec.Path)
		}
		// Only ever remove a directory named after the disk.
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
