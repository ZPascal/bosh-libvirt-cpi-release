package driver

import "errors"

// ErrPersistentDiskUnsupported is returned by domain builders whose backend
// cannot hot-plug a persistent disk into a running domain.
var ErrPersistentDiskUnsupported = errors.New("persistent disks are not supported by this backend")

// ErrPersistentDiskUnavailable is returned by domain builders whose guests
// cannot reach a persistent disk at all, neither hot-plugged nor through the
// legacy host image path (which only LXC's shared filesystem makes visible).
// Attaching a disk fails with it instead of leaving the agent to time out.
var ErrPersistentDiskUnavailable = errors.New("persistent disks are not available on this backend: the guest cannot reach the disk image")

// VMDomainProps holds backend-agnostic VM parameters for domain building.
type VMDomainProps struct {
	CPUs     int
	MemoryMB int
	// Network is the libvirt network name for the VM's interface (e.g. "default").
	// If empty, builders use "default".
	Network string
	// MAC is an optional fixed MAC address for the VM's network interface.
	// If empty, libvirt auto-generates one.
	MAC string
	// Kernel enables direct kernel boot (skips the BIOS/disk bootloader). When
	// set, the VM boots this kernel with the ext4 root disk mounted at /dev/vda.
	Kernel string
	// Arch is the guest architecture ("x86_64" or "aarch64"; empty = the
	// host's), Host the libvirt host (zero = an x86_64 KVM host). On QEMU a
	// guest of another architecture is emulated (TCG); LXC and VirtualBox
	// reject one (see CheckGuestArch).
	Arch string
	Host Host
}

// DomainDiskPaths holds the paths to disk images for a VM domain.
type DomainDiskPaths struct {
	RootDisk      string
	EphemeralDisk string
	// EphemeralFormat is the image format of EphemeralDisk ("qcow2" or "raw");
	// empty means qcow2.
	EphemeralFormat string
	// ConfigDisk is an optional path to a read-only ISO image attached as a
	// config drive. When empty, builders omit the config drive disk entirely.
	ConfigDisk string
}

// EphemeralDiskLayout is how a backend's VMs get their ephemeral disk.
type EphemeralDiskLayout struct {
	// ImageFormat is the format the disk factory creates the image in:
	// "qcow2" (raw when qemu-img is missing on the libvirt host) or "vmdk".
	ImageFormat string
	// Hint is the agent's disk hint for it, as the guest sees the disk: a
	// device or SCSI target. Empty means the guest has no ephemeral device
	// (LXC) and the agent keeps /var/vcap/data on the root filesystem.
	Hint string
	// HostPathHint gives the agent the image path on the host instead of
	// Hint, the hint the QEMU disk-boot backend has always given.
	HostPathHint bool
}

// DomainBuilder produces libvirt XML domain definitions for a specific backend.
type DomainBuilder interface {
	BuildDomain(id string, props VMDomainProps, disks DomainDiskPaths) (string, error)
	// BuildStemcellDomain returns the (never started) placeholder domain for a
	// stemcell of guest architecture arch on the libvirt host.
	BuildStemcellDomain(id, imagePath, arch string, host Host) (string, error)
	// CheckGuestArch fails when the backend can't run guests of arch on the
	// libvirt host. It runs before a stemcell is uploaded and before a VM's
	// disks are created, so a foreign stemcell fails fast and leaks nothing.
	CheckGuestArch(arch string, host Host) error
	DiskImageFormat() string // "vmdk", "raw", "qcow2"
	// EphemeralDisk tells how the backend's VMs get their ephemeral disk, so
	// every backend has to say rather than inherit QEMU's defaults.
	EphemeralDisk() EphemeralDiskLayout
	// BuildPersistentDiskXML returns the <disk> device XML that attaches the
	// persistent disk image (format "qcow2" or "raw") at target (e.g. "vdc")
	// with the given serial, or ErrPersistentDiskUnsupported.
	BuildPersistentDiskXML(imagePath, format, target, serial string) (string, error)
}
