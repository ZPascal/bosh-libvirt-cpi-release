# BOSH Libvirt CPI Release

A BOSH Cloud Provider Interface (CPI) that uses **libvirt** to support multiple virtualization technologies including **QEMU/KVM**, **LXC**

## Features

- **Multi-Hypervisor Support**: Support for different virtualization backends through libvirt
  - QEMU/KVM - Full virtualization with KVM acceleration
  - VirtualBox - Desktop virtualization via libvirt-vbox
  - LXC - Linux Containers
- **Unified Interface**: Single libvirt-based implementation for all hypervisors
- **Flexible Architecture**: Easy switching between hypervisors via configuration
- **Remote Management**: Support for managing VMs on remote hosts via SSH

## Choosing a backend

| Backend | URI | Use case | Disk format |
|---------|-----|----------|-------------|
| QEMU/KVM | `qemu:///system` | Production workloads on KVM-capable Linux hosts | qcow2 |
| VirtualBox | `vbox:///session` | Development on hosts without KVM (needs libvirt with the vbox driver) | vmdk |
| LXC | `lxc:///` | Container workloads, low overhead, shared kernel | raw |

See [docs/HYPERVISOR_CONFIGURATION.md](docs/HYPERVISOR_CONFIGURATION.md) for per-backend installation prerequisites and known limitations.

## Quick Start

### Prerequisites

```bash
# Install libvirt
sudo apt-get install qemu-system-x86 qemu-utils libvirt-daemon-system libvirt-clients virtinst

# For LXC support (optional)
sudo apt-get install lxc libvirt-daemon-driver-lxc

# Start and enable libvirt service
sudo systemctl start libvirtd
sudo systemctl enable libvirtd

# Add user to libvirt group
sudo usermod -aG libvirt $USER
```

### Configuration

Create a CPI configuration file (e.g., `config/cpi.json`):

**For QEMU/KVM (local):**
```json
{
  "BackendURI": "qemu:///system",
  "StoreDir": "~/.bosh_libvirt_cpi",
  "Agent": {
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

**For LXC:**
```json
{
  "BackendURI": "lxc:///",
  "StoreDir": "~/.bosh_libvirt_cpi",
  "Agent": {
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

For remote libvirt hosts add `Host`, `Username`, `PrivateKey`, and `HostKey` fields - see [`config/cpi-qemu-remote.json`](config/cpi-qemu-remote.json).


## Release binaries

Every tag (`v*` or `x.y.z`) publishes the `cpi` binary on the [Releases page](https://github.com/ZPascal/bosh-libvirt-cpi-release/releases), built natively on each platform:

| OS | amd64 | arm64 |
|----|:-----:|:-----:|
| Linux | yes | yes |
| macOS | yes | yes |
| Windows | no | no |

Windows is not offered because the CPI links libvirt's C library, which has no Windows build (see [INSTALL.md](docs/INSTALL.md#5-windows---not-supported)). Each archive contains `cpi`, `LICENSE` and the sample `config/` files, and `checksums.txt` lists the SHA-256 sums. libvirt must be installed on the machine that runs the binary.

## Getting started as a user

To run a BOSH Director with this CPI on your own machine, follow [docs/INSTALL.md](docs/INSTALL.md). It covers host prerequisites, CPI configuration, and `bosh create-env` with the ops files in `manifests/`.

## Set up a BOSH Director in GitHub Actions

The composite action `setup-bosh-director` installs libvirt (QEMU, LXC or VirtualBox) and bootstraps a BOSH Director backed by this CPI on the runner. It runs as steps inside your job, so your own steps can talk to the Director afterwards:

```yaml
steps:
  - uses: actions/checkout@v7
    with:
      repository: ZPascal/bosh-libvirt-cpi-release
      ref: v1.2.3                  # use a tag that contains the action
  - uses: ./.github/actions/setup-bosh-director
    with:
      backend: qemu                # or lxc, vbox
      cpi_binary_version: v1.2.3   # use the release binary; empty = compile from source
  - run: bosh -e "$BOSH_ENV_ALIAS" deployments --client admin --client-secret admin-password
```

The Director is a VM on the runner's libvirt bridge (`192.168.122.x`), so only steps on the same runner can reach it. Release binaries are used when you run outside this repository and not on a `pull_request`; otherwise, or if the download fails, the CPI is compiled from source. Pin the same tag for the checkout and `cpi_binary_version`, because the manifests and the binary should match.

There is also a reusable workflow, `setup-bosh-director.yml`, that wraps the action in its own job and returns the credentials as outputs. Use it only with a persistent runner (`runs_on` input), since a hosted runner and its Director are gone when the job ends. Details: [docs/e2e-backends.md](docs/e2e-backends.md#setup-bosh-director-workflow-setup-bosh-directoryml).

## CI (contributors)

The project's own pipeline (`.github/workflows/tests.yml` and `e2e.yml`) runs a throwaway director plus smoke test for QEMU and LXC on every push and PR. `backend: vbox` is accepted by the action and `e2e.yml`, but the pipeline does not run it yet, so the VirtualBox backend has no CI coverage. A hosted `ubuntu-latest` runner can run VirtualBox (see the limits in [docs/e2e-backends.md](docs/e2e-backends.md#virtualbox-on-hosted-runners)); `e2e.yml`'s `runs_on` input selects a self-hosted runner instead. You do not need the pipeline to use the CPI; see [docs/e2e-backends.md](docs/e2e-backends.md).

## Documentation

- **[Installation Guide](docs/INSTALL.md)** - Installation and Director deployment
- **[CI/CD Workflows](docs/e2e-backends.md)** - E2E pipeline and the reusable `setup-bosh-director` workflow
- **[Hypervisor Configuration Guide](docs/HYPERVISOR_CONFIGURATION.md)** - Per-backend installation prerequisites and known limitations
- **Configuration Examples**:
  - [QEMU/KVM Local](config/cpi-qemu.json)
  - [QEMU/KVM Remote](config/cpi-qemu-remote.json)
  - [LXC](config/cpi-lxc.json)

## Architecture

The CPI uses libvirt as a unified interface to different virtualization technologies:

```
BOSH Director
    ↓
CPI Factory
    ↓
Libvirt Provider
    ↓
┌────────────────────────────────────┐
│         Libvirt API                │
└────────────────────────────────────┘
    ↓           ↓           ↓
┌─────────┐ ┌─────────┐ ┌─────────┐
│QEMU/KVM │ │VBox     │ │ LXC     │
└─────────┘ └─────────┘ └─────────┘
```

The `BackendURI` configuration field determines which virtualization backend libvirt uses.

## Supported Hypervisors

| Hypervisor | URI Format | Status | Use Case |
|------------|-----------|--------|----------|
| **qemu** (KVM) | `qemu:///system` | ✅ Stable | ARM support, good performance |
| **vbox** (VirtualBox) | `vbox:///session` | ⚠️ Beta (no persistent disks, not in CI) | Development on hosts without KVM |
| **lxc** (Containers) | `lxc:///` | ✅ Stable | Lightweight containers, fast setup |

## Building

```bash
cd src/bosh-libvirt-cpi
go build -o ../../bin/cpi ./main
```

## Testing

```bash
cd src/bosh-libvirt-cpi
go test ./...
```

## License

See [LICENSE](LICENSE) file.



