package fakes

import "bosh-libvirt-cpi/driver"

type FakeDomainBuilder struct {
	BuildDomainXML   string
	BuildDomainErr   error
	BuildDomainDisks driver.DomainDiskPaths // disks of the last BuildDomain call
	BuildDomainProps driver.VMDomainProps   // props of the last BuildDomain call

	BuildStemcellDomainXML string
	BuildStemcellDomainErr error
	// BuildStemcellDomainArch and BuildStemcellDomainHost are the arguments
	// of the last call.
	BuildStemcellDomainArch string
	BuildStemcellDomainHost driver.Host

	CheckGuestArchErr   error
	CheckGuestArchCalls []string // arch of each call

	DiskImageFormatResult string

	// EphemeralDiskResult is returned by EphemeralDisk. When it is the zero
	// value, EphemeralDisk returns the layout of the real builder with
	// DiskImageFormatResult.
	EphemeralDiskResult driver.EphemeralDiskLayout

	PersistentDiskXMLResult string
	PersistentDiskXMLErr    error
	PersistentDiskXMLArgs   []string // imagePath, format, target, serial of the last call
}

var _ driver.DomainBuilder = &FakeDomainBuilder{}

func (b *FakeDomainBuilder) BuildDomain(id string, props driver.VMDomainProps, disks driver.DomainDiskPaths) (string, error) {
	b.BuildDomainDisks = disks
	b.BuildDomainProps = props
	return b.BuildDomainXML, b.BuildDomainErr
}

func (b *FakeDomainBuilder) BuildStemcellDomain(id, imagePath, arch string, host driver.Host) (string, error) {
	b.BuildStemcellDomainArch, b.BuildStemcellDomainHost = arch, host
	return b.BuildStemcellDomainXML, b.BuildStemcellDomainErr
}

func (b *FakeDomainBuilder) CheckGuestArch(arch string, host driver.Host) error {
	b.CheckGuestArchCalls = append(b.CheckGuestArchCalls, arch)
	return b.CheckGuestArchErr
}

func (b *FakeDomainBuilder) DiskImageFormat() string { return b.DiskImageFormatResult }

func (b *FakeDomainBuilder) EphemeralDisk() driver.EphemeralDiskLayout {
	if b.EphemeralDiskResult != (driver.EphemeralDiskLayout{}) {
		return b.EphemeralDiskResult
	}
	switch b.DiskImageFormatResult {
	case "dir":
		return driver.EphemeralDiskLayout{ImageFormat: "qcow2"}
	case "ext4":
		return driver.EphemeralDiskLayout{ImageFormat: "qcow2", Hint: "/dev/vdb"}
	case "vmdk":
		return driver.EphemeralDiskLayout{ImageFormat: "vmdk", Hint: "1"}
	default:
		return driver.EphemeralDiskLayout{ImageFormat: "qcow2", HostPathHint: true}
	}
}

func (b *FakeDomainBuilder) BuildPersistentDiskXML(imagePath, format, target, serial string) (string, error) {
	b.PersistentDiskXMLArgs = []string{imagePath, format, target, serial}
	return b.PersistentDiskXMLResult, b.PersistentDiskXMLErr
}
