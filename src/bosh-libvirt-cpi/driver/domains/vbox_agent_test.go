package domains_test

import (
	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	"bosh-libvirt-cpi/driver"
	"bosh-libvirt-cpi/driver/domains"
)

var _ = Describe("VBoxDomainBuilder for BOSH agents", func() {
	build := func(props driver.VMDomainProps, disks driver.DomainDiskPaths) string {
		xml, err := domains.VBoxDomainBuilder{}.BuildDomain("vm-1", props, disks)
		Expect(err).ToNot(HaveOccurred())
		return xml
	}
	disks := driver.DomainDiskPaths{RootDisk: "/r.vmdk", EphemeralDisk: "/e.img"}

	It("puts both disks on a SCSI controller, where the agent looks for them", func() {
		xml := build(driver.VMDomainProps{}, disks)
		Expect(xml).To(ContainSubstring("<controller type='scsi' index='0' model='lsilogic'/>"))
		Expect(xml).To(ContainSubstring("<target dev='sda' bus='scsi'/>"))
		Expect(xml).To(ContainSubstring("<target dev='sdb' bus='scsi'/>"))
	})

	It("inserts the agent settings ISO as a CD-ROM", func() {
		with := disks
		with.ConfigISO = "/store/env.iso"
		xml := build(driver.VMDomainProps{}, with)
		Expect(xml).To(ContainSubstring("device='cdrom'"))
		Expect(xml).To(ContainSubstring("<source file='/store/env.iso'/>"))
		Expect(build(driver.VMDomainProps{}, disks)).ToNot(ContainSubstring("cdrom"))
	})

	It("enables ACPI, without which the EFI firmware hangs", func() {
		Expect(build(driver.VMDomainProps{}, disks)).To(ContainSubstring("<features>\n    <acpi/>\n  </features>"))
	})

	It("sets the MAC address when given one", func() {
		Expect(build(driver.VMDomainProps{MAC: "08:00:27:aa:bb:cc"}, disks)).To(ContainSubstring("<mac address='08:00:27:aa:bb:cc'/>"))
		Expect(build(driver.VMDomainProps{}, disks)).ToNot(ContainSubstring("<mac"))
	})
})
