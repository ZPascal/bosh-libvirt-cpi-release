package domains_test

import (
	"encoding/xml"
	"strings"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	"bosh-libvirt-cpi/driver"
	"bosh-libvirt-cpi/driver/domains"
)

type aarch64DomainXML struct {
	Type string `xml:"type,attr"`
	OS   struct {
		Type struct {
			Arch    string `xml:"arch,attr"`
			Machine string `xml:"machine,attr"`
		} `xml:"type"`
		Kernel  string `xml:"kernel"`
		Cmdline string `xml:"cmdline"`
	} `xml:"os"`
	Features *struct {
		ACPI *struct{} `xml:"acpi"`
	} `xml:"features"`
	CPU struct {
		Mode string `xml:"mode,attr"`
	} `xml:"cpu"`
	Disks []struct {
		Driver struct {
			Type string `xml:"type,attr"`
		} `xml:"driver"`
		Source struct {
			File string `xml:"file,attr"`
		} `xml:"source"`
		Target struct {
			Dev string `xml:"dev,attr"`
		} `xml:"target"`
	} `xml:"devices>disk"`
	Controllers []struct {
		Type  string `xml:"type,attr"`
		Index string `xml:"index,attr"`
		Model string `xml:"model,attr"`
	} `xml:"devices>controller"`
	Interfaces []struct{} `xml:"devices>interface"`
	Consoles   []struct {
		Source struct {
			Path string `xml:"path,attr"`
		} `xml:"source"`
	} `xml:"devices>console"`
}

var (
	bothEmulators = []string{"x86_64", "aarch64"}
	x86KVM        = driver.Host{Arch: "x86_64", KVM: true, GuestArches: bothEmulators}
	aarch64KVM    = driver.Host{Arch: "aarch64", KVM: true, GuestArches: bothEmulators}
	// An aarch64 cloud VM or CI runner without /dev/kvm.
	aarch64NoKVM = driver.Host{Arch: "aarch64", GuestArches: bothEmulators}
)

var _ = Describe("aarch64 guests", func() {
	disks := driver.DomainDiskPaths{RootDisk: "/vms/vm-1/rootfs.img", EphemeralDisk: "/disks/eph/disk.img"}
	props := func(host driver.Host) driver.VMDomainProps {
		return driver.VMDomainProps{CPUs: 2, MemoryMB: 2048, Kernel: "/boot/vmlinuz-arm64", Arch: "aarch64", Host: host}
	}
	parse := func(out string) aarch64DomainXML {
		var d aarch64DomainXML
		Expect(xml.Unmarshal([]byte(out), &d)).To(Succeed(), out)
		return d
	}
	builder := domains.QEMUKernelDomainBuilder{}

	It("emulates an aarch64 virt machine on an x86_64 host", func() {
		out, err := builder.BuildDomain("vm-1", props(x86KVM), disks)
		Expect(err).ToNot(HaveOccurred())
		d := parse(out)

		Expect(d.Type).To(Equal("qemu"))
		Expect(d.OS.Type.Arch).To(Equal("aarch64"))
		Expect(d.OS.Type.Machine).To(Equal("virt"))
		Expect(d.OS.Kernel).To(Equal("/boot/vmlinuz-arm64"))
		Expect(d.OS.Cmdline).To(ContainSubstring("console=ttyAMA0"))
		Expect(d.OS.Cmdline).To(ContainSubstring("root=/dev/vda"))
		Expect(d.OS.Cmdline).To(ContainSubstring("init=/bosh-init"))
		Expect(d.OS.Cmdline).ToNot(ContainSubstring("ttyS0"))
		Expect(d.Features == nil || d.Features.ACPI == nil).To(BeTrue(), "no ACPI on direct-kernel virt")
		Expect(d.CPU.Mode).To(Equal("maximum"))

		Expect(d.Disks).To(HaveLen(2))
		Expect(d.Disks[0].Target.Dev).To(Equal("vda"))
		Expect(d.Disks[0].Driver.Type).To(Equal("raw"), "the ext4 root image")
		Expect(d.Disks[0].Source.File).To(Equal("/vms/vm-1/rootfs.img"))
		Expect(d.Disks[1].Target.Dev).To(Equal("vdb"))
		Expect(d.Disks[1].Driver.Type).To(Equal("qcow2"))
		Expect(d.Interfaces).To(HaveLen(1))
		Expect(d.Consoles).To(HaveLen(1))
		Expect(d.Consoles[0].Source.Path).To(Equal("/tmp/bosh-vm-vm-1-console.log"))

		// libvirt numbers PCI controllers in order; on virt, index 0 must be
		// the pcie-root (seen in CI: "The PCI controller with index='0' must
		// be model='pcie-root' for this machine type").
		Expect(d.Controllers).ToNot(BeEmpty())
		Expect(d.Controllers[0].Type).To(Equal("pci"))
		Expect(d.Controllers[0].Index).To(Equal("0"))
		Expect(d.Controllers[0].Model).To(Equal("pcie-root"))

		rootPorts := 0
		for _, c := range d.Controllers {
			if c.Type == "pci" && c.Model == "pcie-root-port" {
				rootPorts++
			}
		}
		// vda, vdb, the NIC and the memballoon take 4; 8 stay free for
		// hot-plugged persistent disks.
		Expect(rootPorts).To(Equal(4+driver.Aarch64HotplugSlots), "PCIe root ports for the cold-plugged devices plus one per hot-pluggable persistent disk")
	})

	It("uses KVM with the host CPU on an aarch64 host with KVM", func() {
		out, err := builder.BuildDomain("vm-1", props(aarch64KVM), disks)
		Expect(err).ToNot(HaveOccurred())
		d := parse(out)
		Expect(d.Type).To(Equal("kvm"))
		Expect(d.CPU.Mode).To(Equal("host-passthrough"))
	})

	It("emulates on an aarch64 host without KVM", func() {
		out, err := builder.BuildDomain("vm-1", props(aarch64NoKVM), disks)
		Expect(err).ToNot(HaveOccurred())
		d := parse(out)
		Expect(d.Type).To(Equal("qemu"))
		Expect(d.CPU.Mode).To(Equal("maximum"))

		xml, err := builder.BuildStemcellDomain("sc-arm", "/img.ext4", "aarch64", aarch64NoKVM)
		Expect(err).ToNot(HaveOccurred())
		Expect(xml).To(ContainSubstring("<domain type='qemu'>"))
	})

	It("rejects aarch64 disk boot (no kernel): the virt machine would need UEFI firmware", func() {
		p := props(x86KVM)
		p.Kernel = ""
		_, err := builder.BuildDomain("vm-1", p, disks)
		Expect(err).To(MatchError(ContainSubstring("kernel")))
	})

	It("rejects aarch64 on the qcow2 backend, whose root image isn't ext4", func() {
		Expect(domains.QEMUDomainBuilder{}.CheckGuestArch("aarch64", x86KVM)).To(MatchError(ContainSubstring("kernel-boot backend")))
		Expect(domains.QEMUDomainBuilder{}.CheckGuestArch("aarch64", aarch64KVM)).To(HaveOccurred())

		Expect(builder.CheckGuestArch("aarch64", x86KVM)).To(Succeed())
		Expect(builder.CheckGuestArch("x86_64", aarch64KVM)).To(Succeed())
		Expect(domains.QEMUDomainBuilder{}.CheckGuestArch("x86_64", aarch64KVM)).To(Succeed())
		Expect(builder.CheckGuestArch("ppc64le", x86KVM)).To(HaveOccurred())
	})

	It("rejects aarch64 guests on a host without the aarch64 QEMU emulator", func() {
		noArmEmulator := driver.Host{Arch: "x86_64", KVM: true, GuestArches: []string{"x86_64"}}
		Expect(builder.CheckGuestArch("aarch64", noArmEmulator)).To(MatchError(ContainSubstring("no QEMU emulator for aarch64 guests (install qemu-system-arm)")))
		Expect(builder.CheckGuestArch("x86_64", noArmEmulator)).To(Succeed())
		Expect(builder.CheckGuestArch("aarch64", driver.Host{})).To(Succeed(), "an unknown host is assumed to have it")
	})

	It("gives emulated guests the most capable CPU, with a named model on libvirt before 7.1", func() {
		out, err := builder.BuildDomain("vm-1", props(x86KVM), disks)
		Expect(err).ToNot(HaveOccurred())
		Expect(out).To(ContainSubstring("<cpu mode='maximum'/>"))

		old := x86KVM
		old.LibvirtVersion = 6000000
		out, err = builder.BuildDomain("vm-1", props(old), disks)
		Expect(err).ToNot(HaveOccurred())
		Expect(out).To(ContainSubstring("<model fallback='allow'>cortex-a57</model>"))
		Expect(out).ToNot(ContainSubstring("maximum"))

		x86 := driver.VMDomainProps{CPUs: 1, MemoryMB: 512, Arch: "x86_64", Host: old}
		x86.Host.Arch = "aarch64"
		out, err = domains.QEMUDomainBuilder{}.BuildDomain("vm-1", x86, disks)
		Expect(err).ToNot(HaveOccurred())
		Expect(out).To(ContainSubstring("<model fallback='allow'>Nehalem</model>"))
	})

	It("runs native stemcells on LXC and VirtualBox but rejects foreign ones (no emulation)", func() {
		for name, b := range map[string]driver.DomainBuilder{
			"LXC": domains.LXCDomainBuilder{}, "VirtualBox": domains.VBoxDomainBuilder{},
		} {
			Expect(b.CheckGuestArch("aarch64", aarch64NoKVM)).To(Succeed(), name)
			Expect(b.CheckGuestArch("x86_64", x86KVM)).To(Succeed(), name)
			// A stemcell that doesn't record its architecture runs the host's.
			Expect(b.CheckGuestArch("", aarch64KVM)).To(Succeed(), name)

			Expect(b.CheckGuestArch("aarch64", x86KVM)).To(MatchError(name + " can't run aarch64 stemcells on an x86_64 host"))
			Expect(b.CheckGuestArch("x86_64", aarch64KVM)).To(MatchError(ContainSubstring("x86_64 stemcells on an aarch64 host")), name)
		}
	})

	It("emulates x86_64 guests on an aarch64 host", func() {
		for _, kernel := range []string{"", "/boot/vmlinuz"} {
			p := driver.VMDomainProps{CPUs: 1, MemoryMB: 512, Kernel: kernel, Arch: "x86_64", Host: aarch64KVM}
			out, err := domains.QEMUDomainBuilder{}.BuildDomain("vm-1", p, disks)
			Expect(err).ToNot(HaveOccurred())
			Expect(parse(out).Type).To(Equal("qemu"))
			Expect(out).To(ContainSubstring("arch='x86_64' machine='pc'"))
			Expect(parse(out).CPU.Mode).To(Equal("maximum"), "not QEMU's qemu64 baseline")
		}
	})

	It("leaves x86_64 domains on an x86_64 KVM host as before", func() {
		for _, b := range []driver.DomainBuilder{domains.QEMUDomainBuilder{}, builder} {
			kernels := []string{"", "/boot/vmlinuz"}
			if b == driver.DomainBuilder(builder) {
				kernels = kernels[1:] // the kernel-boot backend needs one
			}
			for _, kernel := range kernels {
				base := driver.VMDomainProps{CPUs: 1, MemoryMB: 512, Kernel: kernel}
				want, err := b.BuildDomain("vm-1", base, disks)
				Expect(err).ToNot(HaveOccurred())
				Expect(want).To(ContainSubstring("<domain type='kvm'>"))

				for _, arch := range []string{"x86_64", ""} {
					p := base
					p.Arch, p.Host = arch, x86KVM
					got, err := b.BuildDomain("vm-1", p, disks)
					Expect(err).ToNot(HaveOccurred())
					Expect(got).To(Equal(want))
					Expect(strings.Contains(got, "arch='x86_64' machine='pc'")).To(BeTrue())
				}
			}
		}
	})

	It("emulates x86_64 guests, with a capable CPU, on an x86_64 host without KVM", func() {
		noKVM := driver.Host{Arch: "x86_64", GuestArches: bothEmulators}
		out, err := domains.QEMUDomainBuilder{}.BuildDomain("vm-1", driver.VMDomainProps{CPUs: 1, MemoryMB: 512, Host: noKVM}, disks)
		Expect(err).ToNot(HaveOccurred())
		Expect(parse(out).Type).To(Equal("qemu"))
		Expect(parse(out).CPU.Mode).To(Equal("maximum"))
	})

	It("needs a kernel on the kernel-boot backend: its ext4 root image has no bootloader", func() {
		_, err := builder.BuildDomain("vm-1", driver.VMDomainProps{CPUs: 1, MemoryMB: 512, Arch: "x86_64"}, disks)
		Expect(err).To(MatchError(ContainSubstring("cloud_properties.kernel")))
	})

	It("attaches the root image with the backend's format", func() {
		p := driver.VMDomainProps{CPUs: 1, MemoryMB: 512, Kernel: "/boot/vmlinuz"}
		out, err := builder.BuildDomain("vm-1", p, disks)
		Expect(err).ToNot(HaveOccurred())
		Expect(parse(out).Disks[0].Driver.Type).To(Equal("raw"))

		// The qcow2 backend's root is the stemcell's qcow2 image, kernel or not.
		out, err = domains.QEMUDomainBuilder{}.BuildDomain("vm-1", p, disks)
		Expect(err).ToNot(HaveOccurred())
		Expect(parse(out).Disks[0].Driver.Type).To(Equal("qcow2"))
	})
})
