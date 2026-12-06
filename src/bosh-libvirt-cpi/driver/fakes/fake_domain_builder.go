package fakes

import "bosh-libvirt-cpi/driver"

type FakeDomainBuilder struct {
	BuildDomainXML   string
	BuildDomainErr   error
	BuildDomainDisks driver.DomainDiskPaths // disks of the last BuildDomain call
	BuildDomainProps driver.VMDomainProps   // props of the last BuildDomain call

	BuildStemcellDomainXML string
	BuildStemcellDomainErr error
	// BuildStemcellDomainArchs is arch, hostArch of the last call.
	BuildStemcellDomainArchs []string

	DiskImageFormatResult string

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

func (b *FakeDomainBuilder) BuildStemcellDomain(id, imagePath, arch, hostArch string) (string, error) {
	b.BuildStemcellDomainArchs = []string{arch, hostArch}
	return b.BuildStemcellDomainXML, b.BuildStemcellDomainErr
}

func (b *FakeDomainBuilder) DiskImageFormat() string { return b.DiskImageFormatResult }

func (b *FakeDomainBuilder) BuildPersistentDiskXML(imagePath, format, target, serial string) (string, error) {
	b.PersistentDiskXMLArgs = []string{imagePath, format, target, serial}
	return b.PersistentDiskXMLResult, b.PersistentDiskXMLErr
}
