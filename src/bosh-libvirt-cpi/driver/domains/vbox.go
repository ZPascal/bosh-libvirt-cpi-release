package domains

import (
	"fmt"

	"bosh-libvirt-cpi/driver"
)

var _ driver.DomainBuilder = VBoxDomainBuilder{}

type VBoxDomainBuilder struct{}

func (b VBoxDomainBuilder) DiskImageFormat() string { return "vmdk" }

// EphemeralDisk is a VMDK (VirtualBox can't open the qcow2 v3 images qemu-img
// creates by default) at IDE port 0, device 1 (sdb). The VirtualBox (vSphere)
// stemcell's agent resolves disks by SCSI address and libata puts that disk
// at SCSI target 1 of the root disk's host, so the hint is the target, "1", as
// bosh-virtualbox-cpi gives it.
func (b VBoxDomainBuilder) EphemeralDisk() driver.EphemeralDiskLayout {
	return driver.EphemeralDiskLayout{ImageFormat: "vmdk", Hint: "1"}
}

func (b VBoxDomainBuilder) BuildDomain(id string, props driver.VMDomainProps, disks driver.DomainDiskPaths) (string, error) {
	network := props.Network
	if network == "" {
		network = "default"
	}
	macElem := ""
	if props.MAC != "" {
		macElem = fmt.Sprintf("\n      <mac address='%s'/>", xmlEscape(props.MAC))
	}
	configDiskXML := ""
	if disks.ConfigDisk != "" {
		configDiskXML = fmt.Sprintf(`
    <disk type='file' device='cdrom'>
      <source file='%s'/>
      <target dev='sdc' bus='ide'/>
      <readonly/>
    </disk>`, xmlEscape(disks.ConfigDisk))
	}
	xml := fmt.Sprintf(`<domain type='vbox'>
  <name>%s</name>
  <memory unit='KiB'>%d</memory>
  <vcpu>%d</vcpu>
  <os><type>hvm</type></os>
  <devices>
    <disk type='file' device='disk'>
      <source file='%s'/>
      <target dev='sda' bus='ide'/>
    </disk>
    <disk type='file' device='disk'>
      <source file='%s'/>
      <target dev='sdb' bus='ide'/>
    </disk>%s
    <interface type='network'>%s
      <source network='%s'/>
    </interface>
  </devices>
</domain>`, xmlEscape(id), props.MemoryMB*1024, props.CPUs, xmlEscape(disks.RootDisk), xmlEscape(disks.EphemeralDisk), configDiskXML, macElem, xmlEscape(network))
	return xml, nil
}

func (b VBoxDomainBuilder) CheckGuestArch(arch string, host driver.Host) error {
	return nativeArchOnly("VirtualBox", arch, host)
}

// BuildStemcellDomain returns a domain without disks that only marks the
// stemcell as imported. Attaching the stemcell's VMDK to it would stop
// VirtualBox from creating the VMs' differencing root disks on it.
func (b VBoxDomainBuilder) BuildStemcellDomain(id, _, _ string, _ driver.Host) (string, error) {
	xml := fmt.Sprintf(`<domain type='vbox'>
  <name>%s</name>
  <memory unit='KiB'>524288</memory>
  <vcpu>1</vcpu>
  <os><type>hvm</type></os>
</domain>`, xmlEscape(id))
	return xml, nil
}

// BuildPersistentDiskXML always fails: a VirtualBox guest cannot see the host's
// image path, and the libvirt vbox driver has no hot-plug for it.
func (b VBoxDomainBuilder) BuildPersistentDiskXML(imagePath, format, target, serial string) (string, error) {
	return "", driver.ErrPersistentDiskUnavailable
}
