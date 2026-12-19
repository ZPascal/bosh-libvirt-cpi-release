# BOSH Libvirt CPI - Hypervisor Configuration Guide

This guide explains how to configure the BOSH Libvirt CPI to use different hypervisors through libvirt.

## Overview

The BOSH Libvirt CPI uses libvirt as a unified interface to multiple virtualization technologies. You can easily switch between different hypervisors by changing the `hypervisor` field in your configuration.

## Supported Hypervisors

| Hypervisor | Type | Status | Best For |
|------------|------|--------|----------|
| **qemu** (KVM) | `qemu:///system` | ✅ Stable | ARM support, good performance |
| **vbox** (VirtualBox) | `vbox:///session` | ⚠️ Beta (no persistent disks, not in CI) | Development on hosts without KVM |
| **lxc** (Containers) | `lxc:///` | ✅ Stable | Lightweight containers, fast setup |

## Configuration Parameters

### Common Parameters

| Parameter | Type | Required | Default | Description |
|-----------|------|----------|---------|-------------|
| `hypervisor` | string | No | `qemu` | Hypervisor type: `qemu`, `vbox`, `lxc` |
| `uri` | string | No | Auto-generated | Libvirt connection URI |
| `bin_path` | string | No | `virsh` | Path to virsh binary |
| `store_dir` | string | Yes | - | Directory for VM and disk storage |
| `storage_controller` | string | Yes | - | Storage controller type (IDE, SCSI, SATA) |
| `auto_enable_networks` | boolean | No | `false` | Auto-enable network interfaces |
| `agent` | object | Yes | - | BOSH agent configuration |

### Remote Connection Parameters

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `host` | string | For remote | Remote host address |
| `username` | string | For remote | SSH username |
| `private_key` | string | For remote | Path to SSH private key |

### URI Auto-Generation

If you don't specify a `uri`, it will be automatically generated based on the `hypervisor`:

- `qemu` → `qemu:///system`
- `vbox` → `vbox:///session`
- `lxc` → `lxc:///`

## Hypervisor-Specific Configuration

### QEMU/KVM (Production)

**Prerequisites:**
```bash
# Install QEMU/KVM and libvirt
sudo apt-get install qemu-system-x86 qemu-utils libvirt-daemon-system libvirt-clients

# Start libvirt
sudo systemctl start libvirtd
sudo systemctl enable libvirtd

# Add user to groups
sudo usermod -aG libvirt $USER
sudo usermod -aG kvm $USER
```

**Configuration (Local):**
```json
{
  "hypervisor": "qemu",
  "uri": "qemu:///system",
  "bin_path": "virsh",
  "store_dir": "/var/vcap/store/libvirt",
  "storage_controller": "SATA",
  "auto_enable_networks": true,
  "agent": {
    "mbus": "https://mbus:mbus-password@0.0.0.0:6868",
    "ntp": ["0.pool.ntp.org", "1.pool.ntp.org"],
    "blobstore": {
      "provider": "local",
      "options": {
        "blobstore_path": "/var/vcap/micro_bosh/data/cache"
      }
    }
  }
}
```

**Configuration (Remote via SSH):**
```json
{
  "hypervisor": "qemu",
  "uri": "qemu+ssh://user@remote-host/system",
  "host": "remote-host",
  "username": "user",
  "private_key": "/home/user/.ssh/id_rsa",
  "bin_path": "virsh",
  "store_dir": "/var/vcap/store/libvirt",
  "storage_controller": "SATA",
  "auto_enable_networks": true,
  "agent": { ... }
}
```

**Features:**
- Full hardware virtualization with KVM acceleration
- Best performance for production workloads
- Support for live migration
- Advanced CPU and memory management
- qcow2 disk format with compression and snapshots

### VirtualBox (Development)

**Version pairing (libvirt ↔ VirtualBox).** libvirt's vbox driver accepts only
the VirtualBox API versions it was compiled for, and the range is fixed per
libvirt release (`installUniformedAPI` in `src/vbox/vbox_common.h`). A VirtualBox
outside it installs fine but fails on connect with `internal error: unable to
initialize VirtualBox driver API`; the daemon log says `Libvirt doesn't support
VirtualBox API version <n>`.

| libvirt | VirtualBox it accepts |
|---|---|
| 8.0, 9.0 (Ubuntu 22.04 has 8.0) | 5.2.x, 6.0.x, 6.1.x |
| 9.1 up to 11.x | 6.1.x and 7.0.x |
| 12.0 and later | **7.0.x only** |

**VirtualBox 7.1 and later (7.2, ...) work with no libvirt release**, including
current master. This is read from the source of each tag, not from the libvirt
driver documentation, which still says "6.1 onwards". So the CPI's VirtualBox
backend needs **VirtualBox 7.0.x** with libvirt 9.1 or later; 6.1 only with
libvirt up to 11, and 6.1 is end of life. Of the common Ubuntu releases, 24.04
(libvirt 10.0, VirtualBox 7.0.x in the archive) fits; 22.04 (libvirt 8.0) does not
fit 7.0, and Oracle's 7.1 and later fit nothing.

Only the failing pairing was reproduced here (libvirt 8.0.0 with VirtualBox 7.1.2).
The accepted ranges are from the source and have not been run with this CPI.
Check the host before the first deployment:

```bash
virsh -c vbox:///session list --all          # must print a table, not an error
# on failure, the reason is in the daemon log:
LIBVIRT_LOG_FILTERS="1:vbox" LIBVIRT_LOG_OUTPUTS="1:stderr" libvirtd --timeout 30 &
virsh -c vbox:///session list
```

Sources: [`vbox_common.h` on libvirt master](https://github.com/libvirt/libvirt/blob/master/src/vbox/vbox_common.h)
(compare the tags: 8.0.0 and 9.0.0 cover 5.2 to 6.1, 9.1.0 adds 7.0, 12.0.0 drops 6.1),
[the patch series adding the 7.0 SDK](https://listman.redhat.com/archives/libvir-list/2023-January/237326.html).

**Prerequisites** on the libvirt host:
```bash
# VirtualBox, libvirt's vbox driver, and qemu-img (qemu-utils), which the CPI
# uses to convert stemcells and create ephemeral disks
sudo apt-get install virtualbox libvirt-daemon-system libvirt-daemon-driver-vbox qemu-utils

# The VMs' network: a host-only interface, with the host at 192.168.56.1
sudo VBoxManage hostonlyif create          # creates vboxnet0
sudo VBoxManage hostonlyif ipconfig vboxnet0 --ip 192.168.56.1 --netmask 255.255.255.0

# Restart libvirt
sudo systemctl restart libvirtd
```

**Stemcells:** use vSphere stemcells (e.g.
`https://bosh.io/d/stemcells/bosh-vsphere-esxi-ubuntu-noble`), as
bosh-virtualbox-cpi does. The CPI takes the VMDK out of the stemcell on the
libvirt host and rejects one that reads data from other files (extents or a
backing file outside its own file). Each VM's root disk is a VirtualBox
differencing image on it, so creating a VM copies nothing.

**Configuration** (`cpi.json`, unmarshalled into `cpi.FactoryOpts`; the BOSH job
properties are `backend_uri`, `network` and `store_dir`). `Network` is the
host-only interface the VMs are attached to. A `StoreDir` starting with `~` is
resolved to the home directory on the libvirt host.
```json
{
  "BackendURI": "vbox:///session",
  "Network": "vboxnet0",
  "StoreDir": "/home/user/.bosh_libvirt_cpi",
  "Agent": {
    "mbus": "https://mbus:mbus-password@0.0.0.0:6868",
    "ntp": ["0.pool.ntp.org", "1.pool.ntp.org"]
  }
}
```
The bootstrap agent's local blobstore is added to the VMs' agent settings by
the CPI itself; `Agent` only takes `mbus` and `ntp`.

**Which VirtualBox the VMs run in:** libvirt's vbox driver runs VMs in the
VirtualBox of the user that connects to it, and the CPI creates and releases
their disks with `VBoxManage` as the user it runs commands as. These must be
the same user:
- Without `Host`, the CPI connects to `vbox:///session` and runs `VBoxManage`
  as the user running the CPI.
- With `Host` set, the CPI tunnels to the host's system libvirtd socket over
  SSH and connects as root (the tunnel always uses `vbox+unix:///system`,
  whatever `BackendURI` says), so the SSH `Username` must be `root`.

**Features:**
- Desktop-friendly virtualization (macOS, Windows, Linux)
- No KVM required - runs on any x86 host
- Agent env delivered via ISO config drive (`env.iso`, third IDE disk), read by
  the vSphere stemcell's agent
- vmdk disk format; no persistent disks

### LXC (Containers)

**Prerequisites:**
```bash
# Install LXC and libvirt-lxc driver
sudo apt-get install lxc lxc-templates
sudo apt-get install libvirt-daemon-driver-lxc

# Restart libvirt
sudo systemctl restart libvirtd
```

**Configuration:**
```json
{
  "hypervisor": "lxc",
  "uri": "lxc:///",
  "bin_path": "virsh",
  "store_dir": "/var/vcap/store/libvirt-lxc",
  "storage_controller": "SATA",
  "auto_enable_networks": true,
  "agent": { ... }
}
```

**Features:**
- Lightweight OS-level virtualization
- Fast startup times
- Lower resource overhead
- Shared kernel with host
- Good for development and CI/CD

**Limitations:**
- Linux containers only
- Less isolation than full VMs
- Shared kernel version with host

## Network Configuration

### Default Networks

Each hypervisor may have different default network setups:

**QEMU/KVM:**
- Default network: `default` (virbr0)
- NAT networking enabled by default
- DHCP range: 192.168.122.2-254

**LXC:**
- Bridge networking (lxcbr0)
- Direct host networking possible

### Creating Custom Networks

```bash
# Create network definition
cat > /tmp/bosh-net.xml <<EOF
<network>
  <name>bosh-network</name>
  <forward mode='nat'/>
  <bridge name='virbr-bosh' stp='on' delay='0'/>
  <ip address='192.168.100.1' netmask='255.255.255.0'>
    <dhcp>
      <range start='192.168.100.2' end='192.168.100.254'/>
    </dhcp>
  </ip>
</network>
EOF

# Define and start network
virsh net-define /tmp/bosh-net.xml
virsh net-start bosh-network
virsh net-autostart bosh-network
```

## Storage Configuration

### Storage Locations

By default, VMs and disks are stored in `store_dir`:
- VMs: `{store_dir}/vms/`
- Disks: `{store_dir}/disks/`
- Stemcells: `{store_dir}/stemcells/`

### Disk Formats

Different hypervisors support different disk formats:

| Hypervisor | Default Format | Alternatives |
|------------|---------------|--------------|
| QEMU/KVM | qcow2 | raw, qcow, vmdk |
| VirtualBox | vmdk | - |
| LXC | Directory | - |

Disk images are created with `qemu-img` (qcow2). If `qemu-img` is missing on
the libvirt host, the CPI falls back to a raw image and attaches it as raw.

### Persistent Disks

| Backend | Persistent disks |
|---------|------------------|
| QEMU/KVM, direct kernel boot (`qemu:///system?kernel=1`) | Supported |
| QEMU/KVM, disk boot (`qemu:///system`) | Not supported (use kernel boot) |
| VirtualBox | Not supported |
| LXC | Not supported |

On QEMU, `attach_disk` hot-plugs the disk image into the running VM as a
virtio disk (`vdc`, `vdd`, …) with the first 20 characters of the disk CID as
its serial; `detach_disk` unplugs it. The BOSH agent then partitions, formats
and mounts it at `/var/vcap/store`.

- **Kernel boot:** the CPI rewrites the stemcell's `agent.json` in each VM's
  root filesystem (no bind mounts, `DevicePathResolutionType: virtio`, disk-ID
  transform to `virtio-<serial>`), so warden-boshlite stemcells work.
- **Disk boot:** the stemcell image is used as-is, so its own agent
  configuration applies. The CPI only accepts warden-tar stemcells, whose agent
  bind-mounts persistent disks from a host path, so `attach_disk` succeeds but
  the agent cannot mount the disk; use kernel boot.
- Kernel-boot guests run no udev, so the agent finds the disk by the
  `/dev/vdX` path in the CPI's hint. After a guest reboot, a disk can come back
  under a different name if earlier targets were freed (e.g. after a disk
  migration); recreate the VM in that case.

## Performance Tuning

### QEMU/KVM Optimization

```bash
# Enable KVM nested virtualization (if needed)
sudo modprobe -r kvm_intel
sudo modprobe kvm_intel nested=1

# Verify
cat /sys/module/kvm_intel/parameters/nested

# Make permanent
echo "options kvm_intel nested=1" | sudo tee /etc/modprobe.d/kvm.conf
```

**VM Configuration:**
- Use virtio drivers for best performance
- Enable CPU host-passthrough mode
- Use huge pages for large VMs
- Enable disk caching (write-back mode)

## Troubleshooting

### Connection Issues

```bash
# Test libvirt connection
virsh -c qemu:///system list --all
virsh -c lxc:/// list --all

# Check libvirt service
sudo systemctl status libvirtd

# View logs
sudo journalctl -u libvirtd -f
```

### Permission Issues

```bash
# Check groups
groups $USER

# Add to libvirt group
sudo usermod -aG libvirt $USER

# For KVM
sudo usermod -aG kvm $USER

# Relogin or use
newgrp libvirt
```

### Hypervisor-Specific Issues

**QEMU/KVM:**
```bash
# Verify KVM module loaded
lsmod | grep kvm

# Check CPU virtualization support
egrep -c '(vmx|svm)' /proc/cpuinfo
```

**LXC:**
```bash
# Check LXC installation
lxc-checkconfig

# List containers
lxc-ls -f
```

## Migration Between Hypervisors

To switch from one hypervisor to another:

1. **Backup existing deployments**
2. **Update CPI configuration:**
   ```json
   {
     "hypervisor": "qemu",  // Change this
     "uri": "qemu:///system",  // Update URI
     ...
   }
   ```
3. **Redeploy BOSH Director**
4. **Redeploy workloads**

**Note:** VMs cannot be directly migrated between different hypervisors. You need to redeploy.

## Best Practices

1. **Production:** Use QEMU/KVM for best performance and stability
2. **Development:** Use LXC for easy setup
3. **CI/CD:** Use LXC for fast, lightweight testing
4. **Remote Management:** Use QEMU with SSH for remote deployments
5. **Security:** Use isolated networks and proper firewall rules
6. **Backup:** Regularly backup `store_dir`
7. **Monitoring:** Monitor libvirt logs and VM metrics

## Example Configurations

See the `config/` directory for complete examples:
- `cpi-libvirt.json` - QEMU/KVM local
- `cpi-libvirt-remote.json` - QEMU/KVM remote
- `cpi-lxc.json` - LXC containers

## Further Reading

- [Libvirt Documentation](https://libvirt.org/docs.html)
- [KVM Documentation](https://www.linux-kvm.org/page/Documents)
- [LXC Libvirt Driver](https://libvirt.org/drvlxc.html)
- [BOSH CPI Documentation](https://bosh.io/docs/cpi-api-v1/)
