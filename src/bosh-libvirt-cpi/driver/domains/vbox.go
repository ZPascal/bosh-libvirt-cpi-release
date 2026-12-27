package domains

import (
	"fmt"

	"bosh-libvirt-cpi/driver"
)

var _ driver.DomainBuilder = VBoxDomainBuilder{}

type VBoxDomainBuilder struct{}

func (b VBoxDomainBuilder) DiskImageFormat() string { return "vmdk" }

func (b VBoxDomainBuilder) BuildDomain(id string, props driver.VMDomainProps, disks driver.DomainDiskPaths) (string, error) {
	network := props.Network
	if network == "" {
		network = "default"
	}
	mac := ""
	if props.MAC != "" {
		mac = fmt.Sprintf("\n      <mac address='%s'/>", xmlEscape(props.MAC))
	}
	configDrive := ""
	if disks.ConfigISO != "" {
		configDrive = fmt.Sprintf(`
    <disk type='file' device='cdrom'>
      <source file='%s'/>
      <target dev='hdc' bus='ide'/>
      <readonly/>
    </disk>`, xmlEscape(disks.ConfigISO))
	}
	// The agent of a vSphere stemcell finds its disks by SCSI target: 0 is the
	// system disk, 1 the ephemeral disk.
	xml := fmt.Sprintf(`<domain type='vbox'>
  <name>%s</name>
  <memory unit='KiB'>%d</memory>
  <vcpu>%d</vcpu>
  <os><type>hvm</type></os>
  <features>
    <acpi/>
  </features>
  <devices>
    <controller type='scsi' index='0' model='lsilogic'/>
    <controller type='ide' model='piix4'/>
    <disk type='file' device='disk'>
      <source file='%s'/>
      <target dev='sda' bus='scsi'/>
    </disk>
    <disk type='file' device='disk'>
      <source file='%s'/>
      <target dev='sdb' bus='scsi'/>
    </disk>%s
    <interface type='network'>%s
      <source network='%s'/>
    </interface>
  </devices>
</domain>`, xmlEscape(id), props.MemoryMB*1024, props.CPUs, xmlEscape(disks.RootDisk), xmlEscape(disks.EphemeralDisk), configDrive, mac, xmlEscape(network))
	return xml, nil
}

func (b VBoxDomainBuilder) CheckGuestArch(arch string, host driver.Host) error {
	return nativeArchOnly("VirtualBox", arch, host)
}

func (b VBoxDomainBuilder) BuildStemcellDomain(id, imagePath, _ string, _ driver.Host) (string, error) {
	xml := fmt.Sprintf(`<domain type='vbox'>
  <name>%s</name>
  <memory unit='KiB'>524288</memory>
  <vcpu>1</vcpu>
  <os><type>hvm</type></os>
  <devices>
    <controller type='ide' model='piix4'/>
    <disk type='file' device='disk'>
      <source file='%s'/>
      <target dev='sda' bus='ide'/>
    </disk>
  </devices>
</domain>`, xmlEscape(id), xmlEscape(imagePath))
	return xml, nil
}

func (b VBoxDomainBuilder) BuildPersistentDiskXML(imagePath, format, target, serial string) (string, error) {
	return "", driver.ErrPersistentDiskUnsupported
}
