package stemcell

import (
	"path/filepath"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	bosherr "github.com/cloudfoundry/bosh-utils/errors"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"

	"bosh-libvirt-cpi/driver"
)

// StemcellImpl is the concrete Stemcell implementation backed by a directory on the runner.
type StemcellImpl struct {
	cid  apiv1.StemcellCID
	path string

	driver     driver.Driver
	domBuilder driver.DomainBuilder
	runner     driver.Runner

	logger boshlog.Logger
}

// NewStemcellImpl returns a StemcellImpl for the given CID at path.
func NewStemcellImpl(
	cid apiv1.StemcellCID,
	path string,
	driver driver.Driver,
	domBuilder driver.DomainBuilder,
	runner driver.Runner,
	logger boshlog.Logger,
) StemcellImpl {
	return StemcellImpl{cid, path, driver, domBuilder, runner, logger}
}

func (s StemcellImpl) ID() apiv1.StemcellCID { return s.cid }

func (s StemcellImpl) Path() string { return s.path }

func (s StemcellImpl) ImagePath() string {
	return filepath.Join(s.path, "image."+s.domBuilder.DiskImageFormat())
}

// architectureFile holds the guest architecture recorded at import.
const architectureFile = "architecture"

// Architecture returns the recorded guest architecture; stemcells imported
// before it was recorded (no file) are x86_64. Any other read failure is an
// error, so a flaky runner can't turn an aarch64 stemcell into x86_64.
func (s StemcellImpl) Architecture() (string, error) {
	path := filepath.Join(s.path, architectureFile)
	b, err := s.runner.Get(path)
	if err != nil {
		if _, status, testErr := s.runner.Execute("test", "-e", path); testErr != nil && status == 1 {
			return ArchX86_64, nil
		}
		return "", bosherr.WrapErrorf(err, "Reading stemcell architecture")
	}
	return NormalizeArch(string(b)), nil
}

// Prepare defines the stemcell's placeholder domain for guest architecture arch.
func (s StemcellImpl) Prepare(arch string) error {
	hostArch, err := s.driver.HostArch()
	if err != nil {
		return bosherr.WrapErrorf(err, "Reading libvirt host architecture")
	}

	xml, err := s.domBuilder.BuildStemcellDomain(s.cid.AsString(), s.ImagePath(), arch, hostArch)
	if err != nil {
		return bosherr.WrapErrorf(err, "Building stemcell domain XML")
	}

	err = s.driver.DefineDomain(xml)
	if err != nil {
		return bosherr.WrapErrorf(err, "Defining stemcell domain")
	}

	return nil
}

func (s StemcellImpl) Exists() (bool, error) {
	_, err := s.driver.LookupDomain(s.cid.AsString())
	if err != nil {
		if s.driver.IsMissingDomainErr(err) {
			return false, nil
		}
		return false, bosherr.WrapErrorf(err, "Looking up stemcell domain '%s'", s.cid.AsString())
	}
	return true, nil
}

func (s StemcellImpl) Delete() error {
	err := s.driver.DestroyDomain(s.cid.AsString())
	if err != nil && !s.driver.IsMissingDomainErr(err) {
		return bosherr.WrapErrorf(err, "Destroying stemcell domain '%s'", s.cid.AsString())
	}

	_, _, err = s.runner.Execute("rm", "-rf", s.path)
	if err != nil {
		return bosherr.WrapErrorf(err, "Deleting stemcell '%s'", s.path)
	}

	return nil
}
