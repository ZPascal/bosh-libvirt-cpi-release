package cpi

import (
	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
)

// Misc implements the CPI Info method.
type Misc struct {
	backend string
}

// NewMisc returns a Misc for the given backend URI scheme.
func NewMisc(backend string) Misc {
	return Misc{backend}
}

// Info reports the stemcell formats this CPI accepts.
func (m Misc) Info() (apiv1.Info, error) {
	// VirtualBox boots full disk images and uses the vSphere stemcells.
	if m.backend == "vbox" {
		return apiv1.Info{StemcellFormats: []string{"vsphere-ovf", "vsphere-ova"}}, nil
	}
	// warden-tar is the only format this CPI can provision: stemcell.Factory
	// consumes a warden-tar rootfs tarball (extracted into a directory for LXC
	// or an ext4 image for QEMU kernel boot).
	return apiv1.Info{
		StemcellFormats: []string{"warden-tar"},
	}, nil
}
