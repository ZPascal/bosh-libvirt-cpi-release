package cpi

import (
	"encoding/json"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	bosherr "github.com/cloudfoundry/bosh-utils/errors"

	"bosh-libvirt-cpi/driver"
	bstem "bosh-libvirt-cpi/stemcell"
)

// Stemcells implements the CPI stemcell lifecycle methods.
type Stemcells struct {
	importer bstem.Importer
	finder   bstem.Finder
}

// NewStemcells returns a Stemcells using the given importer and finder.
func NewStemcells(importer bstem.Importer, finder bstem.Finder) Stemcells {
	return Stemcells{importer, finder}
}

func (a Stemcells) CreateStemcell(
	imagePath string, props apiv1.StemcellCloudProps) (apiv1.StemcellCID, error) {

	// stemcell.MF cloud_properties carry the stemcell's architecture; one that
	// doesn't say runs the libvirt host's. An architecture the CPI can't run
	// fails the upload instead of being guessed.
	arch, err := stemcellArch(props)
	if err != nil {
		return apiv1.StemcellCID{}, err
	}

	stemcell, err := a.importer.ImportFromPath(imagePath, arch)
	if err != nil {
		return apiv1.StemcellCID{}, bosherr.WrapErrorf(err, "Importing stemcell from '%s'", imagePath)
	}

	return stemcell.ID(), nil
}

// stemcellArch is the normalized architecture from the stemcell's cloud
// properties; "" when it has none.
func stemcellArch(props apiv1.StemcellCloudProps) (string, error) {
	if props == nil {
		return "", nil
	}
	var cloudProps struct {
		Architecture string `json:"architecture"`
	}
	if err := props.As(&cloudProps); err != nil {
		// A missing cloud_properties section arrives as an empty message.
		if raw, mErr := json.Marshal(props); mErr == nil && string(raw) == "null" {
			return "", nil
		}
		return "", bosherr.WrapError(err, "Parsing stemcell cloud properties")
	}
	arch, err := driver.NormalizeArch(cloudProps.Architecture)
	if err != nil {
		return "", bosherr.WrapError(err, "Reading stemcell architecture")
	}
	return arch, nil
}

func (a Stemcells) DeleteStemcell(cid apiv1.StemcellCID) error {
	stemcell, err := a.finder.Find(cid)
	if err != nil {
		return bosherr.WrapErrorf(err, "Finding stemcell '%s'", cid)
	}

	err = stemcell.Delete()
	if err != nil {
		return bosherr.WrapErrorf(err, "Deleting stemcell '%s'", cid)
	}

	return nil
}
