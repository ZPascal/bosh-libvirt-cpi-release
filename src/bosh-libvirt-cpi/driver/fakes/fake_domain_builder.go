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

func (b *FakeDomainBuilder) BuildPersistentDiskXML(imagePath, format, target, serial string) (string, error) {
	b.PersistentDiskXMLArgs = []string{imagePath, format, target, serial}
	return b.PersistentDiskXMLResult, b.PersistentDiskXMLErr
}
