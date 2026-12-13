package driver

import (
	bosherr "github.com/cloudfoundry/bosh-utils/errors"
)

// The VirtualBox backend gives each VM a differencing image on the stemcell's
// VMDK as its root disk, the way bosh-virtualbox-cpi links clones: a VM costs
// no copy of the stemcell, and it can't write to the stemcell or to another
// VM's disk. libvirt's vbox driver only attaches disk images by path, so the
// images are created and released with VBoxManage on the libvirt host. It runs
// as the runner's user, which has to be the user whose VirtualBox libvirt
// drives (root when the CPI connects over SSH, see docs).
//
// VirtualBox refuses to create a differencing image on a medium attached to a
// VM, so the stemcell's VMDK must never be attached to one: the VirtualBox
// stemcell domain has no disk.

// CreateVBoxDiffImage creates a VDI differencing image at path whose parent
// is the VMDK at parent.
func CreateVBoxDiffImage(runner Runner, parent, path string) error {
	out, _, err := runner.Execute(
		"VBoxManage", "createmedium", "disk",
		"--diffparent", parent,
		"--filename", path,
		"--format", "VDI",
	)
	if err != nil {
		return bosherr.WrapErrorf(err, "Creating VirtualBox differencing image '%s' on '%s': %s", path, parent, out)
	}
	return nil
}

// CloseVBoxMedium removes the image at path from VirtualBox's media registry,
// so a deleted image doesn't linger there as inaccessible and its parent can
// be closed in turn. It fails when the image doesn't exist, isn't a disk
// image, or still has differencing children.
func CloseVBoxMedium(runner Runner, path string) error {
	out, _, err := runner.Execute("VBoxManage", "closemedium", "disk", path)
	if err != nil {
		return bosherr.WrapErrorf(err, "Closing VirtualBox medium '%s': %s", path, out)
	}
	return nil
}
