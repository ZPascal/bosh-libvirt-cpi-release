package disk

import (
	"path/filepath"
	"strconv"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	bosherr "github.com/cloudfoundry/bosh-utils/errors"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"
	boshuuid "github.com/cloudfoundry/bosh-utils/uuid"

	"bosh-libvirt-cpi/driver"
)

// Factory creates and locates persistent disks.
type Factory struct {
	dirPath string
	uuidGen boshuuid.Generator

	driver driver.Driver
	runner driver.Runner

	logger boshlog.Logger
}

// NewFactory returns a Factory storing disks under dirPath.
func NewFactory(
	dirPath string,
	uuidGen boshuuid.Generator,
	driver driver.Driver,
	runner driver.Runner,
	logger boshlog.Logger,
) Factory {
	return Factory{
		dirPath: dirPath,
		uuidGen: uuidGen,

		driver: driver,
		runner: runner,

		logger: logger,
	}
}

// Create creates a qcow2 disk image of size MiB, or a raw one when qemu-img
// is missing on the libvirt host.
func (f Factory) Create(size int) (Disk, error) {
	return f.CreateFormat(size, "qcow2")
}

// CreateFormat creates a disk image of size MiB in format: "qcow2" (raw when
// qemu-img is missing on the libvirt host) or "vmdk" (for VirtualBox, which
// can't open the qcow2 v3 images qemu-img creates by default; it needs
// qemu-img).
func (f Factory) CreateFormat(size int, format string) (Disk, error) {
	if format != "qcow2" && format != "vmdk" {
		return nil, bosherr.Errorf("Unsupported disk image format '%s'", format)
	}

	id, err := f.uuidGen.Generate()
	if err != nil {
		return nil, bosherr.WrapError(err, "Generating disk id")
	}

	id = "disk-" + id

	disk := f.newDisk(apiv1.NewDiskCID(id))

	if _, _, err := f.runner.Execute("mkdir", "-p", disk.Path()); err != nil {
		return nil, bosherr.WrapError(err, "Creating disk parent")
	}

	// A failure from here on must not leave the disk's directory (and a
	// partly written image) on the libvirt host: the caller never learns its id.
	fail := func(err error) (Disk, error) {
		_, _, _ = f.runner.Execute("rm", "-rf", disk.Path())
		return nil, err
	}

	sizeStr := strconv.Itoa(size) + "M"
	out, _, qemuErr := f.runner.Execute("qemu-img", "create", "-f", format, disk.ImagePath(), sizeStr)
	if qemuErr != nil && format == "vmdk" {
		return fail(bosherr.WrapErrorf(qemuErr, "Creating vmdk disk image (VirtualBox needs qemu-img on the libvirt host): %s", out))
	}
	// Without qemu-img, fall back to a sparse raw image via dd (QEMU only).
	if qemuErr != nil {
		// Fall back to sparse raw image via dd.
		_, _, err = f.runner.Execute(
			"dd",
			"if=/dev/zero",
			"of="+disk.ImagePath(),
			"bs=1M",
			"count=0",
			"seek="+strconv.Itoa(size),
		)
		if err != nil {
			return fail(bosherr.WrapErrorf(err, "Creating disk image (qemu-img failed: %s)", out))
		}
		format = "raw"
	} else {
		if _, _, err := f.runner.Execute("chmod", "0644", disk.ImagePath()); err != nil {
			return fail(bosherr.WrapError(err, "Setting disk image permissions"))
		}
	}

	if err := disk.recordFormat(format); err != nil {
		return fail(bosherr.WrapError(err, "Recording disk image format"))
	}

	return disk, nil
}

func (f Factory) Find(cid apiv1.DiskCID) (Disk, error) {
	return f.newDisk(cid), nil
}

func (f Factory) newDisk(cid apiv1.DiskCID) DiskImpl {
	diskPath := filepath.Join(f.dirPath, cid.AsString())
	return NewDiskImpl(cid, diskPath, f.runner, f.logger)
}
