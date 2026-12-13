package driver

import (
	"fmt"
	"strings"
)

// Guest architectures the CPI can create VMs for, spelled the way libvirt
// spells them.
const (
	ArchX86_64  = "x86_64"
	ArchAarch64 = "aarch64"
)

// Host is what the CPI needs to know about the libvirt host, from its
// capabilities: its CPU architecture, whether libvirt offers KVM for guests of
// that architecture (an aarch64 cloud VM or CI runner often has no /dev/kvm),
// the architectures it has a QEMU emulator for, and the libvirt version.
//
// The zero Host is an unknown host, taken as an x86_64 KVM host with every
// emulator and a current libvirt.
type Host struct {
	Arch string
	KVM  bool
	// GuestArches are the architectures libvirt can run hvm (QEMU) guests of.
	GuestArches []string
	// LibvirtVersion is major*1,000,000 + minor*1,000 + release; 0 = unknown.
	LibvirtVersion uint32
}

// Resolved returns h, or an x86_64 KVM host when h is unknown.
func (h Host) Resolved() Host {
	if h.Arch == "" {
		return Host{Arch: ArchX86_64, KVM: true}
	}
	return h
}

// CanEmulate reports whether libvirt on the host has a QEMU emulator for
// guests of arch. An unknown host is assumed to have one.
func (h Host) CanEmulate(arch string) bool {
	if h.Arch == "" {
		return true
	}
	for _, a := range h.GuestArches {
		if a == arch {
			return true
		}
	}
	return false
}

// LibvirtAtLeast reports whether the host runs libvirt major.minor or newer.
// An unknown version is taken as current.
func (h Host) LibvirtAtLeast(major, minor uint32) bool {
	return h.LibvirtVersion == 0 || h.LibvirtVersion >= major*1000000+minor*1000
}

// NormalizeArch maps a stemcell's `architecture` cloud property to a guest
// architecture: arm64/aarch64 → aarch64, x86_64/amd64 → x86_64. Empty means
// the stemcell doesn't say; any other value is an architecture the CPI can't
// run and an error.
func NormalizeArch(arch string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "":
		return "", nil
	case "arm64", "aarch64":
		return ArchAarch64, nil
	case "x86_64", "amd64", "x86-64":
		return ArchX86_64, nil
	default:
		return "", fmt.Errorf("unsupported stemcell architecture %q (supported: x86_64, aarch64)", arch)
	}
}

// GuestArch is the architecture a guest of the (normalized) stemcell
// architecture arch runs. A stemcell that doesn't say runs the host's: that is
// what every stemcell did before the CPI recorded architectures.
func GuestArch(arch string, host Host) string {
	if arch == "" {
		return host.Resolved().Arch
	}
	return arch
}

// AccelerationFor returns the libvirt domain type for a guest of arch on host:
// "kvm" when the guest runs the host's architecture and libvirt offers KVM
// for it, "qemu" (TCG emulation) otherwise. EmulatesNative tells when that
// emulation is a missing KVM rather than a foreign architecture.
func AccelerationFor(arch string, host Host) string {
	host = host.Resolved()
	if GuestArch(arch, host) == host.Arch && host.KVM {
		return "kvm"
	}
	return "qemu"
}

// EmulatesNative reports whether a guest of the host's own architecture is
// emulated because libvirt offers no KVM on the host: it runs many times
// slower, which callers should say.
func EmulatesNative(arch string, host Host) bool {
	host = host.Resolved()
	return GuestArch(arch, host) == host.Arch && !host.KVM
}

// CheckGuestArch is b.CheckGuestArch for a stemcell that declared arch
// (driver.NormalizeArch; empty = it didn't say) and returns the architecture
// its guests run. When the stemcell didn't say, the error explains that the
// host's architecture was assumed and how to declare another.
func CheckGuestArch(b DomainBuilder, arch string, host Host) (string, error) {
	guest := GuestArch(arch, host)
	if err := b.CheckGuestArch(guest, host); err != nil {
		if arch == "" {
			return "", fmt.Errorf("%w (the stemcell doesn't declare its architecture, so the libvirt host's %s was assumed; set `architecture` in the stemcell's cloud_properties to declare another)", err, guest)
		}
		return "", err
	}
	return guest, nil
}

// Aarch64HotplugSlots is the number of PCIe root ports an aarch64 (virt)
// domain is defined with for hot-plugged persistent disks: virt has no
// conventional PCI bus, so each needs a free root port (see HotplugSlots).
const Aarch64HotplugSlots = 8
