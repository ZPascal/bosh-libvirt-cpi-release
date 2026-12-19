package stemcell

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	bosherr "github.com/cloudfoundry/bosh-utils/errors"
	boshcmd "github.com/cloudfoundry/bosh-utils/fileutil"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"
	boshsys "github.com/cloudfoundry/bosh-utils/system"
	boshuuid "github.com/cloudfoundry/bosh-utils/uuid"

	"bosh-libvirt-cpi/driver"
)

// FactoryOpts holds configuration for the stemcell Factory.
type FactoryOpts struct {
	DirPath string
}

// Factory imports stemcell images and locates existing ones.
type Factory struct {
	opts FactoryOpts

	driver     driver.Driver
	domBuilder driver.DomainBuilder
	runner     driver.Runner

	fs         boshsys.FileSystem
	uuidGen    boshuuid.Generator
	compressor boshcmd.Compressor

	// ConvertToQCOW2 converts a raw image to qcow2; injectable for testing.
	ConvertToQCOW2 func(src, dst string) error
	// DecompressImage decompresses a gzip image to dst; injectable for testing.
	DecompressImage func(src, dst string) error

	logTag string
	logger boshlog.Logger
}

// NewFactory returns a Factory with the given options and dependencies.
func NewFactory(
	opts FactoryOpts,
	driver driver.Driver,
	domBuilder driver.DomainBuilder,
	runner driver.Runner,
	fs boshsys.FileSystem,
	uuidGen boshuuid.Generator,
	compressor boshcmd.Compressor,
	logger boshlog.Logger,
) Factory {
	return Factory{
		opts: opts,

		driver:     driver,
		domBuilder: domBuilder,
		runner:     runner,

		fs:         fs,
		uuidGen:    uuidGen,
		compressor: compressor,

		ConvertToQCOW2: func(src, dst string) error {
			out, _, err := runner.Execute("qemu-img", "convert", "-f", "raw", "-O", "qcow2", src, dst)
			if err != nil {
				return bosherr.WrapErrorf(err, "qemu-img: %s", out)
			}
			return nil
		},
		DecompressImage: decompressOrCopy,

		logTag: "stemcell.Factory",
		logger: logger,
	}
}

// ImportFromPath imports the stemcell for guest architecture arch (as
// driver.NormalizeArch returns it; empty = the libvirt host's). A backend that
// can't run arch fails before anything is uploaded.
func (f Factory) ImportFromPath(imagePath, arch string) (Stemcell, error) {
	host, err := f.driver.Host()
	if err != nil {
		return nil, bosherr.WrapError(err, "Reading the libvirt host's capabilities")
	}
	arch, err = driver.CheckGuestArch(f.domBuilder, arch, host)
	if err != nil {
		return nil, bosherr.WrapError(err, "Checking the stemcell's architecture")
	}

	id, err := f.uuidGen.Generate()
	if err != nil {
		return nil, bosherr.WrapError(err, "Generating stemcell id")
	}

	id = "sc-" + id

	stemcellPath := filepath.Join(f.opts.DirPath, id)

	err = f.upload(imagePath, stemcellPath)
	if err != nil {
		return nil, err
	}

	stemcell := f.newStemcell(apiv1.NewStemcellCID(id))

	// Record it where the runner reads it back: for formats upload() copies
	// on the CPI's own filesystem, the stemcell dir may not exist on an SSH
	// runner's host yet.
	if _, _, err = f.runner.Execute("mkdir", "-p", stemcellPath); err == nil {
		err = f.runner.Put(filepath.Join(stemcellPath, architectureFile), []byte(arch))
	}
	if err != nil {
		f.cleanUpPartialImport(stemcell)
		return nil, bosherr.WrapErrorf(err, "Recording stemcell architecture")
	}

	err = stemcell.Prepare(arch, host)
	if err != nil {
		f.cleanUpPartialImport(stemcell)
		return nil, bosherr.WrapErrorf(err, "Preparing stemcell")
	}

	return stemcell, nil
}

func (f Factory) Find(cid apiv1.StemcellCID) (Stemcell, error) {
	return f.newStemcell(cid), nil
}

func (f Factory) newStemcell(cid apiv1.StemcellCID) StemcellImpl {
	path := filepath.Join(f.opts.DirPath, cid.AsString())
	return NewStemcellImpl(cid, path, f.driver, f.domBuilder, f.runner, f.logger)
}

func (f Factory) upload(imagePath, stemcellPath string) error {
	err := f.fs.MkdirAll(stemcellPath, 0755)
	if err != nil {
		return bosherr.WrapError(err, "Creating stemcell parent")
	}

	format := f.domBuilder.DiskImageFormat()
	dstImage := filepath.Join(stemcellPath, "image."+format)

	switch format {
	case "qcow2":
		// The stemcell image is gzip-compressed raw disk; decompress then convert to qcow2.
		// ConvertToQCOW2 runs qemu-img via runner.Execute which may be SSH (remote host).
		// Decompress locally first, then upload the raw file to the remote host before
		// converting, so qemu-img can open it. Clean up the remote raw file afterwards.
		rawTmp := dstImage + ".raw"
		if err := f.DecompressImage(imagePath, rawTmp); err != nil {
			return bosherr.WrapError(err, "Decompressing stemcell image")
		}
		defer func() { _ = os.Remove(rawTmp) }()
		if isSSHRunner(f.runner) {
			if _, _, mkdirErr := f.runner.Execute("mkdir", "-p", filepath.Dir(rawTmp)); mkdirErr == nil {
				if uploadErr := f.runner.Upload(rawTmp, rawTmp); uploadErr == nil {
					defer func() { _, _, _ = f.runner.Execute("rm", "-f", rawTmp) }()
				}
			}
		}
		if err := f.ConvertToQCOW2(rawTmp, dstImage); err != nil {
			return bosherr.WrapErrorf(err, "Converting stemcell image to qcow2")
		}
	case "raw":
		// The bosh-warden-boshlite image is gzip-compressed; decompress to a
		// plain raw filesystem image for libvirt-lxc.
		if err := decompressOrCopy(imagePath, dstImage); err != nil {
			return bosherr.WrapError(err, "Preparing raw stemcell image")
		}
	case "ext4":
		// Build an ext4 raw image from the warden-tar stemcell on the libvirt host.
		// imagePath is the inner `image` file BOSH passes to create_stemcell: a
		// gzip-compressed tar of the rootfs. The steps below run on the host.
		remoteTmpBase := filepath.Dir(dstImage)
		remoteImage := dstImage + ".rootfs.tgz"
		remoteTmpDir := dstImage + ".rootfs"
		remoteMntDir := dstImage + ".mnt"

		// Ensure destination directory exists on the host.
		if _, _, mkErr := f.runner.Execute("mkdir", "-p", remoteTmpBase); mkErr != nil {
			return bosherr.WrapError(mkErr, "Creating stemcell dir on host")
		}

		// Upload the inner image (gzip-tar of rootfs) to the host.
		localAbs := imagePath
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			localAbs = strings.Replace(imagePath, "~", home, 1)
		}
		if uploadErr := f.runner.Upload(localAbs, remoteImage); uploadErr != nil {
			return bosherr.WrapError(uploadErr, "Uploading stemcell image to host")
		}
		defer func() { _, _, _ = f.runner.Execute("rm", "-f", remoteImage) }()

		// Create rootfs staging dir on the host.
		if _, _, err := f.runner.Execute("mkdir", "-p", remoteTmpDir); err != nil {
			return bosherr.WrapError(err, "Creating rootfs tmp dir on host")
		}
		defer func() { _, _, _ = f.runner.Execute("rm", "-rf", remoteTmpDir) }()

		// Extract the rootfs gzip-tar on the host.
		if err := f.extractRootfsTar(remoteImage, remoteTmpDir); err != nil {
			return err
		}

		// Calculate ext4 image size from extracted rootfs.
		duOut, _, _ := f.runner.Execute("du", "-sm", remoteTmpDir)
		sizeMB := 2048 // default 2 GiB
		if duOut != "" {
			var n int
			if _, err := fmt.Sscanf(strings.TrimSpace(duOut), "%d", &n); err == nil && n > 0 {
				sizeMB = n*120/100 + 64
			}
		}
		sizeStr := fmt.Sprintf("%d", sizeMB)

		// Create sparse ext4 image, format it.
		if out, _, err := f.runner.Execute("dd", "if=/dev/zero", "of="+dstImage, "bs=1M", "count=0", "seek="+sizeStr); err != nil {
			return bosherr.WrapErrorf(err, "Creating ext4 image on host: %s", out)
		}
		if out, _, err := f.runner.Execute("mkfs.ext4", "-F", dstImage); err != nil {
			return bosherr.WrapErrorf(err, "Formatting ext4 image on host: %s", out)
		}

		// Mount, copy rootfs, sync, unmount.
		if _, _, err := f.runner.Execute("mkdir", "-p", remoteMntDir); err != nil {
			return bosherr.WrapError(err, "Creating mnt dir on host")
		}
		defer func() {
			_, _, _ = f.runner.Execute("umount", remoteMntDir)
			_, _, _ = f.runner.Execute("rmdir", remoteMntDir)
		}()
		if out, _, err := f.runner.Execute("mount", "-o", "loop", dstImage, remoteMntDir); err != nil {
			return bosherr.WrapErrorf(err, "Mounting ext4 image on host: %s", out)
		}
		if out, _, err := f.runner.Execute("cp", "-a", remoteTmpDir+"/.", remoteMntDir+"/"); err != nil {
			_, _, _ = f.runner.Execute("umount", remoteMntDir)
			return bosherr.WrapErrorf(err, "Copying rootfs into ext4 on host: %s", out)
		}
		_, _, _ = f.runner.Execute("sync")
		_, _, _ = f.runner.Execute("umount", remoteMntDir)
		_, _, _ = f.runner.Execute("sync")
	case "dir":
		remoteTar := dstImage + ".tgz"
		if _, _, mkErr := f.runner.Execute("mkdir", "-p", dstImage); mkErr != nil {
			return bosherr.WrapError(mkErr, "Creating stemcell rootfs directory on remote")
		}
		// SSHRunner.Upload copies imagePath to remoteTar on the remote host; LocalRunner.Upload
		// moves it (rename). After this call, extraction runs from remoteTar on the remote side.
		if uploadErr := f.runner.Upload(imagePath, remoteTar); uploadErr != nil {
			return bosherr.WrapError(uploadErr, "Uploading stemcell tarball to remote host")
		}
		defer func() { _, _, _ = f.runner.Execute("rm", "-f", remoteTar) }()
		if err := f.extractRootfsTar(remoteTar, dstImage); err != nil {
			return err
		}
	case "vmdk":
		if err := f.importVMDK(imagePath, dstImage); err != nil {
			// Nobody learns this stemcell's id: don't leave its directory, or
			// a partly converted image, on the libvirt host.
			_, _, _ = f.runner.Execute("rm", "-rf", stemcellPath)
			return err
		}
	default:
		if err := f.fs.CopyFile(imagePath, dstImage); err != nil {
			return bosherr.WrapErrorf(err, "Uploading stemcell image")
		}
	}

	// chmod only applies to file-based images, not directory/ext4-based ones.
	// For qcow2 with an SSH runner the image lives on the remote host, so use
	// runner.Execute; for all other cases use the local filesystem. importVMDK
	// sets the permissions of the vmdk image on the host itself.
	if format != "dir" && format != "ext4" && format != "vmdk" {
		if format == "qcow2" && isSSHRunner(f.runner) {
			if _, _, err := f.runner.Execute("chmod", "0644", dstImage); err != nil {
				return bosherr.WrapErrorf(err, "Setting stemcell image permissions (remote)")
			}
		} else {
			if err := f.fs.Chmod(dstImage, 0644); err != nil {
				return bosherr.WrapErrorf(err, "Setting stemcell image permissions")
			}
		}
	}

	return nil
}

// importVMDK writes the stemcell's disk to dstImage on the libvirt host as a
// VMDK that VirtualBox VMs get differencing root disks on. imagePath is the
// stemcell's `image`: for a vSphere stemcell (the one bosh-virtualbox-cpi and
// bosh-deployment's virtualbox use) a gzipped tarball of image.ovf and a
// stream-optimized VMDK, or else a VMDK. Everything runs on the libvirt host,
// where the VMs' disks are created.
//
// The VMDK comes from whoever can upload a stemcell and qemu-img runs as root
// on the host, so it is checked to read no other file: a VMDK descriptor's
// extents and a backing file can name any file on the host, which would then
// end up in a VM's disk.
func (f Factory) importVMDK(imagePath, dstImage string) error {
	staging := dstImage + ".import"
	if _, _, err := f.runner.Execute("mkdir", "-p", staging); err != nil {
		return bosherr.WrapError(err, "Creating stemcell import dir on host")
	}
	defer func() { _, _, _ = f.runner.Execute("rm", "-rf", staging) }()

	srcVMDK := filepath.Join(staging, "image.vmdk")
	if isGzipFile(imagePath) {
		tarball := filepath.Join(staging, "image.tgz")
		if err := f.runner.Upload(imagePath, tarball); err != nil {
			return bosherr.WrapError(err, "Uploading stemcell image to host")
		}
		// Extract only the VMDK member, by name from the listing. Extracting
		// everything would let a crafted tarball plant a symlink and then write
		// a file through it, and it keeps the archive's other members (and
		// their ownership) off the host. Plain `tar -t`/`-x` flags work on both
		// GNU tar and bsdtar (macOS hosts).
		listing, _, err := f.runner.Execute("tar", "-tzf", tarball)
		if err != nil {
			return bosherr.WrapErrorf(err, "Listing the stemcell image on host: %s", listing)
		}
		var members []string
		for _, line := range strings.Split(listing, "\n") {
			if name := strings.TrimSpace(line); isPlainVMDKMember(name) {
				members = append(members, name)
			}
		}
		if len(members) != 1 {
			return bosherr.Errorf("Expected one VMDK in the stemcell image (a vSphere stemcell), found %d", len(members))
		}
		if out, _, err := f.runner.Execute("tar", "-xzf", tarball, "-C", staging, "--", members[0]); err != nil {
			return bosherr.WrapErrorf(err, "Extracting stemcell image on host: %s", out)
		}
		// Regular files only: a symlink in the tarball could point anywhere.
		out, _, err := f.runner.Execute("find", staging, "-maxdepth", "1", "-type", "f", "-name", "*.vmdk")
		if err != nil {
			return bosherr.WrapErrorf(err, "Finding the VMDK in the stemcell image: %s", out)
		}
		// The runner's output is stdout followed by stderr: keep only the paths.
		var vmdks []string
		for _, line := range strings.Split(out, "\n") {
			if line = strings.TrimSpace(line); strings.HasPrefix(line, staging+"/") {
				vmdks = append(vmdks, line)
			}
		}
		if len(vmdks) != 1 {
			return bosherr.Errorf("Expected one VMDK in the stemcell image (a vSphere stemcell), found %d", len(vmdks))
		}
		srcVMDK = vmdks[0]
	} else if err := f.runner.Upload(imagePath, srcVMDK); err != nil {
		return bosherr.WrapError(err, "Uploading stemcell image to host")
	}

	if err := f.checkStandaloneVMDK(srcVMDK); err != nil {
		return err
	}
	// A monolithic sparse VMDK, which VirtualBox opens and builds differencing
	// images on (a stream-optimized one it only reads).
	if out, _, err := f.runner.Execute("qemu-img", "convert", "-f", "vmdk", "-O", "vmdk", srcVMDK, dstImage); err != nil {
		return bosherr.WrapErrorf(err, "Converting stemcell image to vmdk: %s", out)
	}
	if _, _, err := f.runner.Execute("chmod", "0644", dstImage); err != nil {
		return bosherr.WrapError(err, "Setting stemcell image permissions")
	}
	return nil
}

// isPlainVMDKMember reports whether a tar member name is a VMDK at the
// archive's top level: no directory part, no "." or ".." and no leading "-".
func isPlainVMDKMember(name string) bool {
	name = strings.TrimPrefix(name, "./")
	return strings.HasSuffix(name, ".vmdk") && !strings.ContainsAny(name, "/\\") &&
		!strings.HasPrefix(name, "-") && name != ".vmdk"
}

// vmdkInfo is the part of `qemu-img info --output=json` checkStandaloneVMDK
// looks at.
type vmdkInfo struct {
	Filename        string `json:"filename"`
	Format          string `json:"format"`
	BackingFilename string `json:"backing-filename"`
	FormatSpecific  struct {
		Data struct {
			Extents []struct {
				Filename string `json:"filename"`
			} `json:"extents"`
		} `json:"data"`
	} `json:"format-specific"`
}

// checkStandaloneVMDK fails unless path is a VMDK whose data is all in path
// itself: no backing file and no extent in another file.
func (f Factory) checkStandaloneVMDK(path string) error {
	out, _, err := f.runner.Execute("qemu-img", "info", "--output=json", "-f", "vmdk", path)
	if err != nil {
		return bosherr.WrapErrorf(err, "Inspecting stemcell VMDK: %s", out)
	}
	// The runner's output is stdout followed by stderr: decode the JSON value
	// at its start and ignore whatever qemu-img printed to stderr after it.
	var info vmdkInfo
	if err := json.NewDecoder(strings.NewReader(out)).Decode(&info); err != nil {
		return bosherr.WrapError(err, "Parsing qemu-img info of the stemcell VMDK")
	}
	if info.Format != "vmdk" {
		return bosherr.Errorf("Stemcell image is %q, not a VMDK", info.Format)
	}
	if info.BackingFilename != "" {
		return bosherr.Errorf("Stemcell VMDK has a backing file (%q); it must be self-contained", info.BackingFilename)
	}
	if len(info.FormatSpecific.Data.Extents) == 0 {
		return bosherr.Error("Stemcell VMDK lists no extents")
	}
	for _, extent := range info.FormatSpecific.Data.Extents {
		if extent.Filename != info.Filename {
			return bosherr.Errorf("Stemcell VMDK reads extent %q outside its own file; it must be self-contained", extent.Filename)
		}
	}
	return nil
}

// isGzipFile reports whether the local file at path starts with the gzip magic.
func isGzipFile(path string) bool {
	in, err := os.Open(filepath.Clean(path))
	if err != nil {
		return false
	}
	defer in.Close() //nolint:errcheck
	magic := make([]byte, 2)
	if _, err := io.ReadFull(in, magic); err != nil {
		return false
	}
	return magic[0] == 0x1f && magic[1] == 0x8b
}

func (f Factory) cleanUpPartialImport(stemcell StemcellImpl) {
	err := stemcell.Delete()
	if err != nil {
		f.logger.Error(f.logTag, "Failed to clean up partially imported stemcell: %s", err)
	}
}

// maxStemcellBytes caps the size of a decompressed stemcell image to guard
// against decompression bombs.
const maxStemcellBytes = 64 << 30 // 64 GiB

// decompressOrCopy writes src to dst, decompressing gzip if detected.
func decompressOrCopy(src, dst string) error {
	src = filepath.Clean(src)
	dst = filepath.Clean(dst)

	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close() //nolint:errcheck

	// Created owner-only; callers widen permissions explicitly where needed.
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer func() {
		_ = out.Close()
		if err != nil {
			_ = os.Remove(dst)
		}
	}()

	gr, gzErr := gzip.NewReader(in)
	if gzErr != nil {
		// Not gzip - rewind and copy as-is.
		if _, err = in.Seek(0, io.SeekStart); err != nil {
			return err
		}
		err = copyLimited(out, in, maxStemcellBytes)
		return err
	}
	defer gr.Close() //nolint:errcheck
	err = copyLimited(out, gr, maxStemcellBytes)
	return err
}

// copyLimited copies src to dst and fails if src holds more than limit bytes,
// instead of silently truncating the image the way io.LimitReader alone would.
func copyLimited(dst io.Writer, src io.Reader, limit int64) error {
	n, err := io.Copy(dst, io.LimitReader(src, limit+1)) // #nosec G110 — limited to limit+1 bytes
	if err != nil {
		return err
	}
	if n > limit {
		return fmt.Errorf("stemcell image exceeds the %d byte limit", limit)
	}
	return nil
}

// isSSHRunner reports whether r routes commands to a remote host over SSH.
// The runner may be wrapped in an ExpandingPathRunner, so we unwrap it.
func isSSHRunner(r driver.Runner) bool {
	type unwrapper interface{ Unwrap() driver.RawRunner }
	if u, ok := r.(unwrapper); ok {
		r = u.Unwrap()
	}
	_, ok := r.(*driver.SSHRunner)
	return ok
}

// extractRootfsTar extracts a gzip tarball into destDir on the host via runner.
// It prefers GNU tar's --no-same-devices and falls back to plain tar when that
// option isn't recognised.
//
// A warden rootfs tarball contains device nodes and files with ownership that
// tar cannot always restore (e.g. "Cannot mknod"), which makes tar exit with
// status 2 even though the regular files extracted fine. Those errors are
// benign here, so exit code 2 is tolerated. The downside is that a genuinely
// fatal tar failure (truncated archive, disk full) also exits 2 and is not
// surfaced; such failures show up downstream when the VM can't boot.
func (f Factory) extractRootfsTar(tarball, destDir string) error {
	out, exitCode, err := f.runner.Execute("tar", "--no-same-devices", "-xzf", tarball, "-C", destDir)
	if err == nil {
		return nil
	}
	if strings.Contains(out, "unrecognized option") || strings.Contains(out, "unknown option") {
		out2, exitCode2, err2 := f.runner.Execute("tar", "-xzf", tarball, "-C", destDir)
		if err2 != nil && exitCode2 != 2 {
			return bosherr.WrapErrorf(err2, "Extracting stemcell rootfs on host: %s", out2)
		}
		return nil
	}
	if exitCode != 2 {
		return bosherr.WrapErrorf(err, "Extracting stemcell rootfs on host: %s", out)
	}
	return nil
}
