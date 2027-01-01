# BOSH Libvirt CPI - Hypervisor Configuration Guide

This guide explains how to configure the BOSH Libvirt CPI to use different hypervisors through libvirt.

## Overview

The BOSH Libvirt CPI uses libvirt as a unified interface to multiple virtualization technologies. You can easily switch between different hypervisors by changing the `hypervisor` field in your configuration.

## Supported Hypervisors

| Hypervisor | Type | Status | Best For |
|------------|------|--------|----------|
| **lxc** (Containers) | `lxc:///` | ✅ Stable | Lightweight containers, fast setup |
| **qemu** (KVM) | `qemu:///system` | ✅ Stable | ARM support, good performance |

## Configuration Parameters

### Common Parameters

| Parameter | Type | Required | Default | Description |
|-----------|------|----------|---------|-------------|
| `hypervisor` | string | No | `qemu` | Hypervisor type: qemu or lxc |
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

**Versions.** libvirt's vbox driver only works with the VirtualBox versions it
was built for (`src/vbox/vbox_common.h`):

| libvirt | VirtualBox |
|---|---|
| 8.0, 9.0 | 5.2, 6.0, 6.1 |
| 9.1 to 11.x | 6.1, 7.0 |
| 12.0 and later | 7.0 |

No libvirt release works with VirtualBox 7.1 or later. Any other mismatch shows
up as `unable to initialize VirtualBox driver API` when connecting.

Ubuntu 24.04 ships a matching pair in its archive
([`libvirt-daemon-driver-vbox`](https://packages.ubuntu.com/noble-updates/libvirt-daemon-driver-vbox)
10.0.0 and `virtualbox` 7.0.16; check with `apt-cache policy virtualbox`).
Ubuntu 26.04 ships VirtualBox 7.2, which doesn't work.

**Prerequisites** on the libvirt host:

```bash
sudo apt-get install virtualbox libvirt-daemon-system libvirt-daemon-driver-vbox qemu-utils

# The VMs' network, with the host at 192.168.56.1
VBoxManage hostonlyif create   # creates vboxnet0
VBoxManage hostonlyif ipconfig vboxnet0 --ip 192.168.56.1 --netmask 255.255.255.0

virsh -c vbox:///session list --all   # must print a table, not an error
```

Use vSphere stemcells. [`manifests/vbox-cpi.yml`](../manifests/vbox-cpi.yml)
explains how to deploy a Director.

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
| LXC | Directory | - |
| VirtualBox | VMDK | - |

QEMU disk images are created with `qemu-img` (qcow2). If `qemu-img` is missing on
the libvirt host, the CPI falls back to a raw image and attaches it as raw.

### Persistent Disks

| Backend | Persistent disks |
|---------|------------------|
| QEMU/KVM, direct kernel boot (`qemu:///system?kernel=1`) | Supported |
| QEMU/KVM, disk boot (`qemu:///system`) | Not supported (use kernel boot) |
| LXC | Not supported |
| VirtualBox (`vbox:///session`) | Supported |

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

On VirtualBox, disks are VMDK images. Each VM gets a SATA controller with four
ports, the only controller VirtualBox can hot-plug, and `attach_disk` and
`detach_disk` drive it with `VBoxManage`. The agent finds a disk by the serial of
its port (`BOSHSATA0`–`BOSHSATA3`). VMs created before SATA support have no
ports; recreate them to attach a disk.

`reboot_vm` presses the VM's power button, waits up to two minutes for the guest
to power off and starts it again; a guest that stays on is reset. VirtualBox's
own reboot is only a reset, which loses unwritten files.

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
