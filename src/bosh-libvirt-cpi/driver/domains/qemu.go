package domains

import (
	"fmt"
	"strings"

	"bosh-libvirt-cpi/driver"
)

var _ driver.DomainBuilder = QEMUDomainBuilder{}

type QEMUDomainBuilder struct{}

func (b QEMUDomainBuilder) DiskImageFormat() string { return "qcow2" }

// EphemeralDisk keeps the image-path hint the QEMU disk-boot backend has
// always given; the stemcell's own agent configuration applies there.
func (b QEMUDomainBuilder) EphemeralDisk() driver.EphemeralDiskLayout {
	return driver.EphemeralDiskLayout{ImageFormat: "qcow2", HostPathHint: true}
}

func (b QEMUDomainBuilder) BuildDomain(id string, props driver.VMDomainProps, disks driver.DomainDiskPaths) (string, error) {
	return qemuDomain(id, props, disks, "qcow2")
}

// CheckGuestArch accepts x86_64 guests only: an aarch64 guest needs direct
// kernel boot of an ext4 root, which only the kernel-boot backend builds; the
// qcow2 stemcell image here is a whole partitioned disk.
func (b QEMUDomainBuilder) CheckGuestArch(arch string, host driver.Host) error {
	if driver.GuestArch(arch, host) == driver.ArchAarch64 {
		return fmt.Errorf("aarch64 stemcells need the QEMU kernel-boot backend (qemu:///system?kernel=1, ext4 stemcell images)")
	}
	return checkQEMUArch(arch, host)
}

// qemuSystemPackage names the Debian/Ubuntu package with the QEMU emulator
// for a guest architecture.
var qemuSystemPackage = map[string]string{
	driver.ArchX86_64:  "qemu-system-x86",
	driver.ArchAarch64: "qemu-system-arm",
}

// checkQEMUArch accepts the guest architectures the CPI builds domains for
// when libvirt on the host has a QEMU emulator for them.
func checkQEMUArch(arch string, host driver.Host) error {
	a := driver.GuestArch(arch, host)
	pkg, ok := qemuSystemPackage[a]
	if !ok {
		return fmt.Errorf("QEMU can't run %s guests", a)
	}
	if !host.CanEmulate(a) {
		return fmt.Errorf("libvirt on the host has no QEMU emulator for %s guests (install %s)", a, pkg)
	}
	return nil
}

// BuildStemcellDomain is the placeholder domain for the stemcell's guest
// architecture; libvirt refuses to define one the host can't run (e.g. an
// x86_64 KVM domain on an aarch64 host).
func (b QEMUDomainBuilder) BuildStemcellDomain(id, imagePath, arch string, host driver.Host) (string, error) {
	osFeatures := `<os><type arch='x86_64' machine='pc'>hvm</type></os>
  <features><acpi/><apic/></features>`
	if driver.GuestArch(arch, host) == driver.ArchAarch64 {
		// No <acpi/>: on virt it needs UEFI firmware. The domain never starts.
		osFeatures = `<os><type arch='aarch64' machine='virt'>hvm</type></os>`
	}

	xml := fmt.Sprintf(`<domain type='%s'>
  <name>%s</name>
  <memory unit='KiB'>524288</memory>
  <vcpu>1</vcpu>
  %s
  <devices>
    <disk type='file' device='disk'>
      <driver name='qemu' type='qcow2'/>
      <source file='%s'/>
      <target dev='vda' bus='virtio'/>
    </disk>
    <serial type='pty'><target port='0'/></serial>
    <console type='pty'><target type='serial' port='0'/></console>
  </devices>
</domain>`, driver.AccelerationFor(arch, host), xmlEscape(id), osFeatures, xmlEscape(imagePath))
	return xml, nil
}

// QEMUKernelDomainBuilder is like QEMUDomainBuilder but uses direct kernel
// boot: the stemcell is built as an ext4 image that the kernel mounts as root
// on /dev/vda. The kernel path is supplied per-VM via VMDomainProps.Kernel.
type QEMUKernelDomainBuilder struct{}

var _ driver.DomainBuilder = QEMUKernelDomainBuilder{}

// DiskImageFormat returns "ext4" so the stemcell factory creates an ext4
// disk image from the rootfs tarball that the kernel can mount as root.
func (b QEMUKernelDomainBuilder) DiskImageFormat() string { return "ext4" }

// EphemeralDisk is vdb in the domain XML. Kernel-boot guests use virtio
// device resolution (see the vm package's configureAgentForVirtioDisks), so
// the agent needs the guest device, not the image path on the host.
func (b QEMUKernelDomainBuilder) EphemeralDisk() driver.EphemeralDiskLayout {
	return driver.EphemeralDiskLayout{ImageFormat: "qcow2", Hint: "/dev/vdb"}
}

// BuildDomain boots the given kernel with the ext4 root image as a raw disk.
func (b QEMUKernelDomainBuilder) BuildDomain(id string, props driver.VMDomainProps, disks driver.DomainDiskPaths) (string, error) {
	return qemuDomain(id, props, disks, "raw")
}

func (b QEMUKernelDomainBuilder) BuildStemcellDomain(id, imagePath, arch string, host driver.Host) (string, error) {
	return QEMUDomainBuilder{}.BuildStemcellDomain(id, imagePath, arch, host)
}

// CheckGuestArch accepts x86_64 and aarch64 guests, emulated when the host
// can't run them natively.
func (b QEMUKernelDomainBuilder) CheckGuestArch(arch string, host driver.Host) error {
	return checkQEMUArch(arch, host)
}

// qemuPersistentDiskXML is the hot-pluggable virtio disk for a persistent disk
// image. The serial shows up in the guest as /dev/disk/by-id/virtio-<serial>.
func qemuPersistentDiskXML(imagePath, format, target, serial string) string {
	if format == "" {
		format = "qcow2"
	}
	return fmt.Sprintf(`<disk type='file' device='disk'>
  <driver name='qemu' type='%s'/>
  <source file='%s'/>
  <target dev='%s' bus='virtio'/>
  <serial>%s</serial>
</disk>`, xmlEscape(format), xmlEscape(imagePath), xmlEscape(target), xmlEscape(serial))
}

func (b QEMUDomainBuilder) BuildPersistentDiskXML(imagePath, format, target, serial string) (string, error) {
	return qemuPersistentDiskXML(imagePath, format, target, serial), nil
}

func (b QEMUKernelDomainBuilder) BuildPersistentDiskXML(imagePath, format, target, serial string) (string, error) {
	return qemuPersistentDiskXML(imagePath, format, target, serial), nil
}

// ephemeralFormat is the libvirt driver type for the ephemeral disk image:
// qcow2 unless disk.Factory fell back to a raw dd image.
func ephemeralFormat(disks driver.DomainDiskPaths) string {
	if disks.EphemeralFormat == "" {
		return "qcow2"
	}
	return disks.EphemeralFormat
}

// aarch64ColdPluggedPCIe is the number of root ports defined for the domain's
// own virtio devices (vda, vdb, the NIC and the default memballoon), so that
// about driver.Aarch64HotplugSlots stay free. It only sizes the domain: the
// CPI counts the live domain's free root ports before each hot-plug.
const aarch64ColdPluggedPCIe = 4

// qemuDomain is a QEMU domain for the guest architecture: an x86_64 "pc"
// machine that boots its root disk or a given kernel, or an aarch64 "virt"
// machine with direct kernel boot. rootDriver is the root image's libvirt
// driver type ("qcow2" for the qcow2 backend, "raw" for an ext4 image).
func qemuDomain(id string, props driver.VMDomainProps, disks driver.DomainDiskPaths, rootDriver string) (string, error) {
	network := props.Network
	if network == "" {
		network = "default"
	}
	macElem := ""
	if props.MAC != "" {
		macElem = fmt.Sprintf("\n      <mac address='%s'/>", xmlEscape(props.MAC))
	}

	arch := driver.GuestArch(props.Arch, props.Host)
	domType := driver.AccelerationFor(arch, props.Host)

	// Only a qcow2 root disk has a bootloader: an ext4 root image (and the
	// virt machine, which would need UEFI firmware) boots a given kernel.
	if props.Kernel == "" && (rootDriver == "raw" || arch == driver.ArchAarch64) {
		return "", fmt.Errorf("%s guests on this backend need direct kernel boot (cloud_properties.kernel): their root disk has no bootloader", arch)
	}

	// osBlock is <os> plus what follows it before <devices>; extraDevices
	// trails the console.
	var osBlock, extraDevices string
	switch arch {
	case driver.ArchX86_64:
		if props.Kernel == "" {
			osBlock = `<os><type arch='x86_64' machine='pc'>hvm</type></os>`
		} else {
			// Direct kernel boot: boot the given kernel with the ext4 rootfs
			// image on /dev/vda and init=/bosh-init, skipping the bootloader.
			osBlock = kernelOS("x86_64", "pc", props.Kernel, "ttyS0")
		}
		osBlock += "\n  <features><acpi/><apic/></features>"
		if domType == "qemu" {
			osBlock += "\n  " + emulatedCPU(arch, props.Host)
		}
	case driver.ArchAarch64:
		// No <acpi/>: direct kernel boot on virt uses a device tree. KVM runs
		// the host CPU.
		cpu := emulatedCPU(arch, props.Host)
		if domType == "kvm" {
			cpu = "<cpu mode='host-passthrough'/>"
		}
		osBlock = kernelOS("aarch64", "virt", props.Kernel, "ttyAMA0") + "\n  " + cpu
		// index 0 must be the pcie-root on virt; the root ports hang off it.
		extraDevices = "\n    <controller type='pci' index='0' model='pcie-root'/>" +
			strings.Repeat("\n    <controller type='pci' model='pcie-root-port'/>", aarch64ColdPluggedPCIe+driver.Aarch64HotplugSlots)
	default:
		return "", fmt.Errorf("QEMU can't run %s guests", arch)
	}

	return fmt.Sprintf(`<domain type='%s'>
  <name>%s</name>
  <memory unit='KiB'>%d</memory>
  <vcpu>%d</vcpu>
  %s
  <devices>
    <disk type='file' device='disk'>
      <driver name='qemu' type='%s'/>
      <source file='%s'/>
      <target dev='vda' bus='virtio'/>
    </disk>
    <disk type='file' device='disk'>
      <driver name='qemu' type='%s'/>
      <source file='%s'/>
      <target dev='vdb' bus='virtio'/>
    </disk>
    <interface type='network'>%s
      <source network='%s'/>
      <model type='virtio'/>
    </interface>
    <serial type='file'>
      <source path='/tmp/bosh-vm-%s-console.log'/>
      <target port='0'/>
    </serial>
    <console type='file'>
      <source path='/tmp/bosh-vm-%s-console.log'/>
      <target type='serial' port='0'/>
    </console>%s
  </devices>
</domain>`, domType, xmlEscape(id), props.MemoryMB*1024, props.CPUs, osBlock,
		xmlEscape(rootDriver), xmlEscape(disks.RootDisk), xmlEscape(ephemeralFormat(disks)), xmlEscape(disks.EphemeralDisk),
		macElem, xmlEscape(network), xmlEscape(id), xmlEscape(id), extraDevices), nil
}

// emulatedCPU is the CPU of a TCG-emulated guest: the most capable one QEMU
// emulates (x86_64 binaries built for x86-64-v2 and newer need more than the
// default qemu64). mode='maximum' needs libvirt 7.1; older libvirt gets a
// named model that still covers x86-64-v2 or ARMv8.0.
func emulatedCPU(arch string, host driver.Host) string {
	if host.LibvirtAtLeast(7, 1) {
		return "<cpu mode='maximum'/>"
	}
	model := "Nehalem"
	if arch == driver.ArchAarch64 {
		model = "cortex-a57"
	}
	return fmt.Sprintf("<cpu mode='custom' match='exact'><model fallback='allow'>%s</model></cpu>", model)
}

// kernelOS is the <os> element for direct kernel boot of an ext4 root on
// /dev/vda with the serial console on console.
func kernelOS(arch, machine, kernel, console string) string {
	return fmt.Sprintf(`<os>
    <type arch='%s' machine='%s'>hvm</type>
    <kernel>%s</kernel>
    <cmdline>root=/dev/vda rw console=%s init=/bosh-init</cmdline>
  </os>`, arch, machine, xmlEscape(kernel), console)
}
