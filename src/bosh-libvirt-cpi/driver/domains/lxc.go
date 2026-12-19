package domains

import (
	"fmt"

	"bosh-libvirt-cpi/driver"
)

var _ driver.DomainBuilder = LXCDomainBuilder{}

type LXCDomainBuilder struct{}

func (b LXCDomainBuilder) DiskImageFormat() string { return "dir" }

// nativeArchOnly rejects a guest architecture other than the libvirt host's
// for backends that run the guest on the host CPU without emulation, where it
// would otherwise start and then fail silently (exec format error). The
// stemcell and VM factories check it (CheckGuestArch) before building domains.
func nativeArchOnly(backend, arch string, host driver.Host) error {
	host = host.Resolved()
	if guest := driver.GuestArch(arch, host); guest != host.Arch {
		return fmt.Errorf("%s can't run %s stemcells on an %s host", backend, guest, host.Arch)
	}
	return nil
}

func (b LXCDomainBuilder) CheckGuestArch(arch string, host driver.Host) error {
	return nativeArchOnly("LXC", arch, host)
}

// EphemeralDisk has no hint: LXC guests have no ephemeral device and can't
// see the host path. An agent with virtio resolution would wait for that
// path (newer agents then abort bootstrap); without a hint /var/vcap/data
// stays on the rootfs (see the vm package's provisionLXCRootfs).
func (b LXCDomainBuilder) EphemeralDisk() driver.EphemeralDiskLayout {
	return driver.EphemeralDiskLayout{ImageFormat: "qcow2"}
}

func (b LXCDomainBuilder) BuildDomain(id string, props driver.VMDomainProps, disks driver.DomainDiskPaths) (string, error) {
	ifaceXML := ""
	// Always enable SYS_ADMIN so containers can run sysctl (required by BOSH postgres pre-start).
	// Also enable privnet for proper network namespace isolation when a MAC address is provided.
	privnetXML := ""
	if props.MAC != "" {
		privnetXML = "\n      <privnet/>"
		ifaceXML = fmt.Sprintf(`
    <interface type='network'>
      <mac address='%s'/>
      <source network='default'/>
    </interface>`, xmlEscape(props.MAC))
	}
	xml := fmt.Sprintf(`<domain type='lxc'>
  <name>%s</name>
  <memory unit='KiB'>%d</memory>
  <vcpu>%d</vcpu>
  <os>
    <type>exe</type>
    <init>/bosh-lxc-init</init>
    <initenv name='PATH'>/var/vcap/bosh/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin</initenv>
  </os>
  <features>%s
    <capabilities policy='default'>
      <sys_admin state='on'/>
    </capabilities>
  </features>
  <devices>%s
    <filesystem type='mount'>
      <source dir='%s'/>
      <target dir='/'/>
    </filesystem>
    <!-- EphemeralDisk is a directory bind-mount, not a disk image file. -->
    <filesystem type='mount'>
      <source dir='%s'/>
      <target dir='/mnt/ephemeral'/>
    </filesystem>
    <filesystem type='mount'>
      <source dir='/sys/fs/cgroup'/>
      <target dir='/sys/fs/cgroup'/>
    </filesystem>
    <console type='pty'/>
  </devices>
</domain>`, xmlEscape(id), props.MemoryMB*1024, props.CPUs, privnetXML, ifaceXML, xmlEscape(disks.RootDisk), xmlEscape(disks.EphemeralDisk))
	return xml, nil
}

func (b LXCDomainBuilder) BuildStemcellDomain(id, imagePath, _ string, _ driver.Host) (string, error) {
	xml := fmt.Sprintf(`<domain type='lxc'>
  <name>%s</name>
  <memory unit='KiB'>524288</memory>
  <vcpu>1</vcpu>
  <os><type>exe</type><init>/var/vcap/bosh/bin/bosh-agent</init>
    <initarg>-C</initarg>
    <initarg>/var/vcap/bosh/agent.json</initarg>
    <initarg>-P</initarg>
    <initarg>linux</initarg>
  </os>
  <devices>
    <filesystem type='mount'>
      <source dir='%s'/>
      <target dir='/'/>
    </filesystem>
  </devices>
</domain>`, xmlEscape(id), xmlEscape(imagePath))
	return xml, nil
}

func (b LXCDomainBuilder) BuildPersistentDiskXML(imagePath, format, target, serial string) (string, error) {
	return "", driver.ErrPersistentDiskUnsupported
}
