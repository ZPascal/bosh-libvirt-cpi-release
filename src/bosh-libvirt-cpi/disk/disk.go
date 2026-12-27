package disk

import (
	"path/filepath"
	"strings"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	bosherr "github.com/cloudfoundry/bosh-utils/errors"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"

	"bosh-libvirt-cpi/driver"
)

// DiskImpl is the concrete Disk implementation backed by a directory on the runner.
type DiskImpl struct {
	cid  apiv1.DiskCID
	path string

	runner driver.Runner
	logger boshlog.Logger
}

// NewDiskImpl returns a DiskImpl for the given CID at path.
func NewDiskImpl(
	cid apiv1.DiskCID,
	path string,
	runner driver.Runner,
	logger boshlog.Logger,
) DiskImpl {
	return DiskImpl{cid, path, runner, logger}
}

func (d DiskImpl) ID() apiv1.DiskCID { return d.cid }

func (d DiskImpl) Path() string { return d.path }

func (d DiskImpl) ImagePath() string {
	return filepath.Join(d.path, "disk.img")
}

// qcow2Magic is the first 4 bytes of every qcow2 image.
const qcow2Magic = "QFI\xfb"

// formatPath records the image format chosen when the disk was created.
func (d DiskImpl) formatPath() string {
	return filepath.Join(d.path, "format")
}

func (d DiskImpl) recordFormat(format string) error {
	return d.runner.Put(d.formatPath(), []byte(format))
}

// Format returns the recorded image format. The image header is not trusted
// on every attach: the guest writes the first bytes of a raw image and could
// make it look like qcow2 (with a backing file of its choosing).
func (d DiskImpl) Format() (string, error) {
	if b, err := d.runner.Get(d.formatPath()); err == nil {
		if format := strings.TrimSpace(string(b)); format == "qcow2" || format == "raw" || format == "vmdk" {
			return format, nil
		}
	}

	// Disks created before the format was recorded have never been attached
	// to a QEMU guest as a block device: probe once and record the result.
	out, _, err := d.runner.Execute("head", "-c", "4", d.ImagePath())
	if err != nil {
		return "", bosherr.WrapErrorf(err, "Probing format of '%s'", d.ImagePath())
	}
	format := "raw"
	if strings.HasPrefix(out, qcow2Magic) {
		format = "qcow2"
	}
	if err := d.recordFormat(format); err != nil {
		return "", bosherr.WrapErrorf(err, "Recording format of '%s'", d.ImagePath())
	}
	return format, nil
}

func (d DiskImpl) Exists() (bool, error) {
	_, _, err := d.runner.Execute("ls", d.path)
	if err != nil {
		// directory does not exist
		return false, nil
	}

	return true, nil
}

func (d DiskImpl) Delete() error {
	_, _, err := d.runner.Execute("rm", "-rf", d.path)
	if err != nil {
		return bosherr.WrapErrorf(err, "Deleting disk '%s'", d.path)
	}

	return nil
}
