package domains_test

import (
	"encoding/xml"
	"strings"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	"bosh-libvirt-cpi/driver"
	"bosh-libvirt-cpi/driver/domains"
)

var _ = Describe("VBoxDomainBuilder", func() {
	var builder domains.VBoxDomainBuilder

	BeforeEach(func() {
		builder = domains.VBoxDomainBuilder{}
	})

	It("returns vmdk as disk format", func() {
		Expect(builder.DiskImageFormat()).To(Equal("vmdk"))
	})

	Describe("BuildDomain", func() {
		It("contains domain name, controller, and disk paths", func() {
			xml, err := builder.BuildDomain("vm-123", driver.VMDomainProps{CPUs: 2, MemoryMB: 1024},
				driver.DomainDiskPaths{RootDisk: "/root.vmdk", EphemeralDisk: "/eph.vmdk"})
			Expect(err).To(BeNil())
			Expect(xml).To(ContainSubstring("vm-123"))
			Expect(xml).To(ContainSubstring("ide"))
			Expect(xml).To(ContainSubstring("/root.vmdk"))
			Expect(xml).To(ContainSubstring("/eph.vmdk"))
		})

		It("includes a network interface using the default network when Network is empty", func() {
			xml, err := builder.BuildDomain("vm-vbox-net", driver.VMDomainProps{CPUs: 1, MemoryMB: 512},
				driver.DomainDiskPaths{RootDisk: "/r.vmdk", EphemeralDisk: "/e.vmdk"})
			Expect(err).To(BeNil())
			Expect(xml).To(ContainSubstring("<interface"))
			Expect(xml).To(ContainSubstring("network='default'"))
		})

		It("uses the configured network name when Network is set", func() {
			xml, err := builder.BuildDomain("vm-vbox-net2", driver.VMDomainProps{CPUs: 1, MemoryMB: 512, Network: "bosh"},
				driver.DomainDiskPaths{RootDisk: "/r.vmdk", EphemeralDisk: "/e.vmdk"})
			Expect(err).To(BeNil())
			Expect(xml).To(ContainSubstring("network='bosh'"))
		})

		It("sets the interface MAC address when MAC is set", func() {
			result, err := builder.BuildDomain("vm-vbox-mac", driver.VMDomainProps{CPUs: 1, MemoryMB: 512, MAC: "52:54:00:ab:cd:12"},
				driver.DomainDiskPaths{RootDisk: "/r.vmdk", EphemeralDisk: "/e.vmdk"})
			Expect(err).To(BeNil())
			Expect(result).To(ContainSubstring("<mac address='52:54:00:ab:cd:12'/>"))
			var v interface{}
			Expect(xml.NewDecoder(strings.NewReader(result)).Decode(&v)).To(Succeed())
		})

		It("omits the MAC element when MAC is empty", func() {
			result, err := builder.BuildDomain("vm-vbox-nomac", driver.VMDomainProps{CPUs: 1, MemoryMB: 512},
				driver.DomainDiskPaths{RootDisk: "/r.vmdk", EphemeralDisk: "/e.vmdk"})
			Expect(err).To(BeNil())
			Expect(result).ToNot(ContainSubstring("<mac "))
		})

		It("does not use vboxsf driver", func() {
			xml, err := builder.BuildDomain("vm-vbox-drv", driver.VMDomainProps{CPUs: 1, MemoryMB: 512},
				driver.DomainDiskPaths{RootDisk: "/r.vmdk", EphemeralDisk: "/e.vmdk"})
			Expect(err).To(BeNil())
			Expect(xml).ToNot(ContainSubstring("vboxsf"))
		})

		It("encodes memory as KiB", func() {
			xml, err := builder.BuildDomain("vm-mem", driver.VMDomainProps{CPUs: 1, MemoryMB: 512},
				driver.DomainDiskPaths{RootDisk: "/r.vmdk", EphemeralDisk: "/e.vmdk"})
			Expect(err).To(BeNil())
			// 512 MB * 1024 = 524288 KiB
			Expect(xml).To(ContainSubstring("524288"))
		})

		It("escapes XML special characters in id and disk paths", func() {
			result, err := builder.BuildDomain("vm&<vbox>", driver.VMDomainProps{CPUs: 1, MemoryMB: 512},
				driver.DomainDiskPaths{RootDisk: "/path&root.vmdk", EphemeralDisk: "/path&eph.vmdk"})
			Expect(err).To(BeNil())
			Expect(result).To(ContainSubstring("vm&amp;&lt;vbox&gt;"))
			Expect(result).To(ContainSubstring("/path&amp;root.vmdk"))
			Expect(result).To(ContainSubstring("/path&amp;eph.vmdk"))
			var v interface{}
			Expect(xml.NewDecoder(strings.NewReader(result)).Decode(&v)).To(Succeed())
		})

		It("omits cdrom disk when ConfigDisk is empty", func() {
			result, err := builder.BuildDomain("vm-vbox-nocd", driver.VMDomainProps{CPUs: 1, MemoryMB: 512},
				driver.DomainDiskPaths{RootDisk: "/r.vmdk", EphemeralDisk: "/e.vmdk"})
			Expect(err).To(BeNil())
			Expect(result).ToNot(ContainSubstring("cdrom"))
			Expect(result).ToNot(ContainSubstring("sdc"))
		})

		It("includes cdrom disk when ConfigDisk is set", func() {
			xmlStr, err := builder.BuildDomain("vm-vbox-cd", driver.VMDomainProps{CPUs: 1, MemoryMB: 512},
				driver.DomainDiskPaths{RootDisk: "/r.vmdk", EphemeralDisk: "/e.vmdk", ConfigDisk: "/vms/vm-1/env.iso"})
			Expect(err).To(BeNil())
			Expect(xmlStr).To(ContainSubstring("device='cdrom'"))
			Expect(xmlStr).To(ContainSubstring("/vms/vm-1/env.iso"))
			Expect(xmlStr).To(ContainSubstring("dev='sdc'"))
			Expect(xmlStr).To(ContainSubstring("<readonly/>"))
			var v interface{}
			Expect(xml.NewDecoder(strings.NewReader(xmlStr)).Decode(&v)).To(Succeed())
		})

		It("escapes XML special characters in ConfigDisk path", func() {
			result, err := builder.BuildDomain("vm-vbox-esc", driver.VMDomainProps{CPUs: 1, MemoryMB: 512},
				driver.DomainDiskPaths{RootDisk: "/r.vmdk", EphemeralDisk: "/e.vmdk", ConfigDisk: "/path&env.iso"})
			Expect(err).To(BeNil())
			Expect(result).To(ContainSubstring("/path&amp;env.iso"))
			var v interface{}
			Expect(xml.NewDecoder(strings.NewReader(result)).Decode(&v)).To(Succeed())
		})
	})

	Describe("EphemeralDisk", func() {
		It("is a VMDK the agent finds at SCSI target 1, the sdb (IDE port 0, device 1) of the domain", func() {
			Expect(builder.EphemeralDisk()).To(Equal(driver.EphemeralDiskLayout{ImageFormat: "vmdk", Hint: "1"}))
			xml, err := builder.BuildDomain("vm-1", driver.VMDomainProps{CPUs: 1, MemoryMB: 512},
				driver.DomainDiskPaths{RootDisk: "/root.vdi", EphemeralDisk: "/eph/disk.img"})
			Expect(err).ToNot(HaveOccurred())
			Expect(xml).To(MatchRegexp(`<source file='/eph/disk.img'/>\s*<target dev='sdb' bus='ide'/>`))
		})
	})

	Describe("BuildStemcellDomain", func() {
		It("names the stemcell but attaches no disk, so VMs can get differencing images on its VMDK", func() {
			xml, err := builder.BuildStemcellDomain("sc-123", "/image.vmdk", "x86_64", driver.Host{Arch: "x86_64", KVM: true})
			Expect(err).To(BeNil())
			Expect(xml).To(ContainSubstring("sc-123"))
			Expect(xml).ToNot(ContainSubstring("/image.vmdk"))
			Expect(xml).ToNot(ContainSubstring("<disk"))
		})

		It("uses vbox domain type", func() {
			xml, err := builder.BuildStemcellDomain("sc-vbox", "/img.vmdk", "x86_64", driver.Host{Arch: "x86_64", KVM: true})
			Expect(err).To(BeNil())
			Expect(xml).To(ContainSubstring("type='vbox'"))
		})
	})
})
