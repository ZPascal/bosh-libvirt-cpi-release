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

	vmdk bool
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

// WithVMDK returns a Factory creating VMDK images, VirtualBox's own format.
func (f Factory) WithVMDK() Factory {
	f.vmdk = true
	return f
}

func (f Factory) Create(size int) (Disk, error) {
	id, err := f.uuidGen.Generate()
	if err != nil {
		return nil, bosherr.WrapError(err, "Generating disk id")
	}

	id = "disk-" + id

	disk := f.newDisk(apiv1.NewDiskCID(id))

	if _, _, err := f.runner.Execute("mkdir", "-p", disk.Path()); err != nil {
		return nil, bosherr.WrapError(err, "Creating disk parent")
	}

	if f.vmdk {
		return disk, f.createVMDK(disk, size)
	}

	sizeStr := strconv.Itoa(size) + "M"
	// Try qemu-img first (produces qcow2 for QEMU/KVM); fall back to dd (raw).
	format := "qcow2"
	out, _, qemuErr := f.runner.Execute("qemu-img", "create", "-f", "qcow2", disk.ImagePath(), sizeStr)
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
			return nil, bosherr.WrapErrorf(err, "Creating disk image (qemu-img failed: %s)", out)
		}
		format = "raw"
	} else {
		if _, _, err := f.runner.Execute("chmod", "0644", disk.ImagePath()); err != nil {
			return nil, bosherr.WrapError(err, "Setting disk image permissions")
		}
	}

	if err := disk.recordFormat(format); err != nil {
		return nil, bosherr.WrapError(err, "Recording disk image format")
	}

	return disk, nil
}

func (f Factory) createVMDK(disk DiskImpl, size int) error {
	out, _, err := f.runner.Execute("VBoxManage", "createmedium", "disk",
		"--filename", disk.ImagePath(), "--size", strconv.Itoa(size), "--format", "VMDK")
	if err != nil {
		return bosherr.WrapErrorf(err, "Creating disk image: %s", out)
	}
	// createmedium registers the disk; attaching it registers it again.
	if out, _, err := f.runner.Execute("VBoxManage", "closemedium", "disk", disk.ImagePath()); err != nil {
		return bosherr.WrapErrorf(err, "Releasing new disk image: %s", out)
	}

	if err := disk.recordFormat("vmdk"); err != nil {
		return bosherr.WrapError(err, "Recording disk image format")
	}
	return nil
}

func (f Factory) Find(cid apiv1.DiskCID) (Disk, error) {
	return f.newDisk(cid), nil
}

func (f Factory) newDisk(cid apiv1.DiskCID) DiskImpl {
	diskPath := filepath.Join(f.dirPath, cid.AsString())
	return NewDiskImpl(cid, diskPath, f.runner, f.logger)
}
