# CI/CD Workflows

> The E2E sections below describe the repository's own test pipeline (contributors). The [Setup BOSH Director workflow](#setup-bosh-director-workflow-setup-bosh-directoryml) is meant for reuse from other repositories. To install the CPI on your own host, see [INSTALL.md](INSTALL.md).

## Releases (`release.yml`)

Pushing a tag builds `cpi` natively for linux/amd64, linux/arm64, darwin/amd64 and darwin/arm64 (cgo + libvirt means no cross-compiling), then publishes the archives and `checksums.txt` as a GitHub release. Windows is not built because libvirt has no Windows build. It can also be run manually for an existing tag via `workflow_dispatch`.

## Overview

Tests run on every push and PR to `main`. The E2E suite spins up a real BOSH director on the CI runner, deploys a smoke test, and tears everything down. Two backends are tested in parallel: QEMU/KVM and LXC. The VirtualBox backend is not part of the pipeline yet; see [VirtualBox on hosted runners](#virtualbox-on-hosted-runners).

```
tests.yml
├── unit-tests
├── build
├── e2e (matrix: qemu, lxc)  →  e2e.yml
├── integration-tests-qemu
├── integration-tests-lxc
├── code-quality
└── security-scan
```

---

## E2E workflow (`e2e.yml`)

Everything runs in a single job on one runner. The BOSH director is a VM inside the runner's libvirt network (`192.168.122.x`), so setup, tests, and teardown all have to be on the same machine.

**What it does, in order:**

1. Install libvirt and the backend (QEMU, LXC or VirtualBox)
2. Generate an SSH key so the director VM can reach libvirt on the host
3. Build the CPI release tarball and download the stemcell
4. Boot the BOSH director with `bosh create-env` (runs in background, polled until healthy)
5. Wait for the director API and task worker to be ready
6. Upload the stemcell and a BOSH release to the director
7. Deploy a smoke test deployment
8. Verify the deployment is reachable
9. Delete the director (`bosh delete-env`) - runs even if earlier steps failed

**Inputs:**

| Input | Required | Default | Description |
|-------|----------|---------|-------------|
| `backend` | yes | - | `qemu`, `lxc` or `vbox` |
| `bosh_cli_version` | no | `v7.10.8` | BOSH CLI version to install |
| `runs_on` | no | `ubuntu-latest` | Runner label. The Director lives on this runner, so a self-hosted runner has to carry everything the backend needs (VirtualBox: see below) |

**Calling it from another workflow:**

```yaml
jobs:
  e2e:
    uses: ./.github/workflows/e2e.yml
    with:
      backend: qemu
```

---

## Backends

### QEMU/KVM

Director and deployment VMs are full QEMU guests. The host kernel is copied to `/tmp/vmlinuz` and used for direct-kernel boot. Director IP is `192.168.122.10`.

### LXC

Director runs as an LXC container. Requires a few host tweaks the workflow applies automatically: unprivileged user namespaces, `kernel.shmmax` for postgres, and `shutdown_timeout = 0` in libvirtd so idle shutdown doesn't tear down the container's network interface. Director IP is `192.168.122.11`.

### VirtualBox

Director and deployment VMs are VirtualBox VMs on the host-only network `vboxnet0` (host `192.168.56.1`, director `192.168.56.6`, smoke test `192.168.56.20`). They boot the vSphere stemcell (`bosh-vsphere-esxi-ubuntu-noble`); the agent settings come from an `env.iso` config drive. The CPI needs `qemu-img` on the libvirt host, and the director reaches libvirt over SSH as root (see [HYPERVISOR_CONFIGURATION.md](HYPERVISOR_CONFIGURATION.md#virtualbox-development)). Persistent disks are not supported, so the smoke test deploys without one.

| | QEMU | LXC | VirtualBox |
|---|---|---|---|
| Director IP | `192.168.122.10` | `192.168.122.11` | `192.168.56.6` |
| libvirt URI | `qemu:///system` | `lxc:///` | `vbox:///session` |
| Main manifest | `manifests/qemu-cpi.yml` | `manifests/lxc-cpi.yml` | `manifests/vbox-cpi.yml` |
| Run by `tests.yml` | yes | yes | no |

### VirtualBox on hosted runners

The pipeline does not run `backend: vbox` yet. Whether it can is settled by the probe run on branch `probe/vbox-hosted-runner` (Actions run 49144168314), which checked the three blockers on `ubuntu-latest` and `ubuntu-24.04`:

| Check | `ubuntu-latest` (Ubuntu 26.04, kernel `7.0.0-1020-azure`) | `ubuntu-24.04` (kernel `7.0.0-1020-azure`) |
|---|---|---|
| VirtualBox from the Ubuntu archive (`virtualbox` + `virtualbox-dkms` + the kernel headers) | builds `vboxdrv` (VirtualBox 7.2.6) and loads it | VirtualBox 7.0.16 fails to build against the kernel (`modpost` errors on the KVM symbol namespace) |
| VirtualBox from the Oracle repository | not needed | VirtualBox 7.2.22 builds and loads |
| A VM starts with `kvm_amd` loaded | yes (VirtualBox uses AMD-V with nested paging, `/dev/kvm` is present, Secure Boot is off) | yes (with the Oracle build) |

The probe shows VirtualBox itself starting a VM on a hosted runner, but not that the CPI can use it: libvirt's vbox driver rejects the VirtualBox versions in the table (7.2.6, 7.2.22) and accepts only 7.0.x, as the first limit below explains. The `setup-bosh-director` action installs the archive's `virtualbox` package, so `backend: vbox` fails at the first libvirt connection until it installs a 7.0.x build instead. Limits to expect before relying on it:

- **The hosted-runner job as written cannot pass.** libvirt accepts only VirtualBox 7.0.x with a current release (6.1.x up to libvirt 11); `ubuntu-latest` installs VirtualBox 7.2.6 from the archive, which libvirt rejects with `unable to initialize VirtualBox driver API`. The probe started its VM with `VBoxManage`, never through libvirt, so it did not see this. Making the job work needs VirtualBox 7.0.x (the Oracle repository's `virtualbox-7.0`, on a runner whose kernel it builds against) and a libvirt of 9.1 or later. The pairings are in [HYPERVISOR_CONFIGURATION.md](HYPERVISOR_CONFIGURATION.md#virtualbox-development).
- **Only a bare VM was probed.** The probe started a VM without disks and waited 15 seconds. Booting a vSphere stemcell, the host-only network between the runner and the director, and a full create-env, upload, deploy cycle have not run on a hosted runner. Add the job as an optional check and watch a few full runs before making it required.
- **Kernel-bound.** The VirtualBox kernel modules are built by DKMS for the runner image's kernel on every run. A new image or kernel can break it, and `ubuntu-24.04` already needs the Oracle repository. Pin the runner label only if you are prepared to maintain that.
- **Nested virtualization.** The runner is itself a VM and the guests run on its nested AMD-V/VT-x, so their speed depends on the runner host. The QEMU job takes about 50 minutes in the PR checks; budget at least that until a full VirtualBox run has been timed.
- **x86_64 Linux only.** Only the x86_64 Ubuntu runners were probed; arm64 and macOS runners were not.
- **Host-only network, no internet.** The guests only reach the runner at `192.168.56.1`; nothing routes or NATs `vboxnet0` to the internet, unlike libvirt's `default` network. The job therefore downloads the BOSH release on the runner and uploads the file, because `bosh upload-release <url>` makes the Director fetch the URL itself. A deployment that needs the internet from a guest would fail.
- **No persistent disks.** The smoke test cannot cover them (the QEMU job verifies the hot-plugged disk).
- **One director per runner.** Fixed addresses and `/tmp/bosh_libvirt_cpi` mean one run per runner at a time; a self-hosted runner has to be ephemeral or cleaned between runs (the job's cleanup step runs `bosh delete-env`).
- **Self-hosted runners** need the same packages (`virtualbox`, DKMS and headers or a matching Oracle package, `libvirt-daemon-system`, `libvirt-daemon-driver-vbox`, `qemu-utils`), root SSH access to the runner itself, and passwordless `sudo`. Pass the label with `runs_on`.

---

## Setup BOSH Director composite action (`.github/actions/setup-bosh-director`)

Steps 1-5 of the E2E workflow (host setup, libvirt install, SSH key, release build, `bosh create-env`, wait for API and worker) live in a composite action. `e2e.yml` and `setup-bosh-director.yml` both use it, so they cannot drift apart. Because a composite action runs as steps inside the caller's job, the Director stays reachable by later steps on the same runner.

The action also has `cpi_binary_version`. When set, and the caller is outside the CPI repository and not a `pull_request` run, it downloads the matching Linux binary from GitHub Releases, verifies the SHA-256 and copies it into `src/bosh-libvirt-cpi/` and patches the CI workspace's copy of the `libvirt_cpi` spec and packaging so the package installs it instead of running `go build` (nothing is committed). In that case Go is not installed on the runner and the `golang-1-linux` package is stubbed, so the compile VM doesn't download Go either. If the download fails it warns and compiles from source. Inside this repo it is never used, so the project's own tests always compile the code under test. Pin the same tag for the checkout and the binary so manifests and binary match.

It expects the CPI repository to be checked out at the workspace root and exports `DIRECTOR_IP`, `BOSH_ENV_ALIAS`, `DIRECTOR_NAME`, `DEPLOYMENT_NAME`, `DEPLOYMENT_IP`, `LIBVIRT_HOST_IP`, `STEMCELL_URL`, `KERNEL_PATH` (QEMU) and `LIBVIRT_HOST_KEY` to later steps via `GITHUB_ENV`. Use it directly from another repository to run your own steps against the Director in the same job:

```yaml
steps:
  - uses: actions/checkout@v7
    with:
      repository: ZPascal/bosh-libvirt-cpi-release
      ref: main
  - uses: ./.github/actions/setup-bosh-director
    with:
      backend: qemu
  - run: bosh -e "$BOSH_ENV_ALIAS" deployments --client admin --client-secret admin-password
```

---

## Setup BOSH Director workflow (`setup-bosh-director.yml`)

A thin reusable-workflow wrapper around the composite action above. It only handles director bootstrap and emits credentials as job outputs. Intended for callers that run their own persistent runner and want to manage the director lifecycle separately from their test steps.

It can be called from any repository: it checks out the CPI repository (`cpi_repository`) rather than the caller's. On a hosted runner the Director disappears when the job ends, so use `runs_on` with a persistent runner, or use the composite action to keep everything in one job.

```yaml
uses: ZPascal/bosh-libvirt-cpi-release/.github/workflows/setup-bosh-director.yml@main
```

**Inputs:**

| Input | Required | Default | Description |
|-------|----------|---------|-------------|
| `backend` | yes | - | `qemu`, `lxc` or `vbox` |
| `bosh_cli_version` | no | `v7.10.8` | BOSH CLI version to install |
| `cpi_repository` | no | `ZPascal/bosh-libvirt-cpi-release` | Repo providing the release, manifests, scripts |
| `cpi_ref` | no | empty | Branch, tag or SHA of the CPI repo. Empty = the caller's own commit inside the CPI repo, otherwise the default branch |
| `runs_on` | no | `ubuntu-latest` | Runner label. The Director lives on this runner, so use a persistent one if later jobs need it |
| `cpi_version` | no | `latest` | Release tag whose release `cpi` binary is packed into the BOSH release. Not used inside the CPI repo or on `pull_request` (source is compiled). Empty = always compile |

**Important:** this workflow does not work with `e2e.yml` - they both assume the director is reachable from the same runner. `e2e.yml` runs everything in one job by design.

**Outputs:**

| Output | Description |
|--------|-------------|
| `director-url` | `https://<ip>:25555` |
| `director-ca-cert` | Base64-encoded PEM CA cert |
| `bosh-client` | `admin` |
| `bosh-client-secret` | Admin password (masked in logs) |
| `bosh-env-alias` | BOSH env alias (`qemu-ci`, `lxc-ci` or `vbox-ci`) |
| `bosh-state-b64` | Base64-encoded `bosh-state.json` (needed for teardown) |
| `bosh-vars-b64` | Base64-encoded `bosh-vars.yml` (needed for teardown) |
| `libvirt-private-key-b64` | Base64-encoded SSH private key (needed for teardown) |

**Example:**

```yaml
jobs:
  setup:
    uses: ./.github/workflows/setup-bosh-director.yml
    with:
      backend: lxc
      runs_on: my-persistent-runner   # the Director VM stays on this machine

  my-tests:
    needs: setup
    runs-on: my-persistent-runner     # same machine as setup
    steps:
      - name: Decode CA cert
        run: echo "${{ needs.setup.outputs.director-ca-cert }}" | base64 -d > /tmp/ca.crt
      - name: Run tests
        env:
          BOSH_ENVIRONMENT: ${{ needs.setup.outputs.director-url }}
          BOSH_CA_CERT: /tmp/ca.crt
          BOSH_CLIENT: ${{ needs.setup.outputs.bosh-client }}
          BOSH_CLIENT_SECRET: ${{ needs.setup.outputs.bosh-client-secret }}
        run: # your test commands here
```

---

## Failure diagnostics

Each backend has a diagnostics script that collects logs when a step fails:

- `.github/scripts/e2e-debug-qemu.sh <stage>`
- `.github/scripts/e2e-debug-lxc.sh <stage>`
- `.github/scripts/e2e-debug-vbox.sh <stage>`

Stages: `wait`, `upload`, `deploy`, `verify`, `worker`.
