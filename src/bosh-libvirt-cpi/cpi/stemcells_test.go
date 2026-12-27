package cpi_test

import (
	"encoding/json"
	"errors"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"

	"bosh-libvirt-cpi/cpi"
	stemcellfakes "bosh-libvirt-cpi/stemcell/fakes"
)

var _ = Describe("Stemcells", func() {
	var (
		importer  *stemcellfakes.FakeImporter
		finder    *stemcellfakes.FakeStemcellFinder
		stemcells cpi.Stemcells
	)

	BeforeEach(func() {
		importer = &stemcellfakes.FakeImporter{}
		finder = &stemcellfakes.FakeStemcellFinder{}
		stemcells = cpi.NewStemcells(importer, finder)
	})

	Describe("CreateStemcell", func() {
		It("imports and returns stemcell ID", func() {
			fakeStemcell := stemcellfakes.NewFakeStemcell("sc-123")
			importer.ImportResult = fakeStemcell

			cid, err := stemcells.CreateStemcell("/path/to/image", apiv1.CloudPropsImpl{})
			Expect(err).ToNot(HaveOccurred())
			Expect(cid.AsString()).To(Equal("sc-123"))
			Expect(importer.ImportFromPathArg).To(Equal("/path/to/image"))
		})

		It("passes the stemcell's architecture from its cloud properties", func() {
			importer.ImportResult = stemcellfakes.NewFakeStemcell("sc-arm")
			for props, want := range map[string]string{
				`{"architecture":"arm64"}`:   "aarch64",
				`{"architecture":"aarch64"}`: "aarch64",
				`{"architecture":"x86_64"}`:  "x86_64",
				`{"architecture":"amd64"}`:   "x86_64",
				`{}`:                         "",
				`null`:                       "",
			} {
				_, err := stemcells.CreateStemcell("/path/to/image", apiv1.CloudPropsImpl{RawMessage: json.RawMessage(props)})
				Expect(err).ToNot(HaveOccurred(), props)
				Expect(importer.ImportFromPathArch).To(Equal(want), props)
			}

			_, err := stemcells.CreateStemcell("/path/to/image", apiv1.CloudPropsImpl{})
			Expect(err).ToNot(HaveOccurred(), "no cloud_properties")
			Expect(importer.ImportFromPathArch).To(Equal(""))
		})

		It("rejects architectures it can't run and unparsable cloud properties", func() {
			importer.ImportResult = stemcellfakes.NewFakeStemcell("sc-x")
			for props, want := range map[string]string{
				`{"architecture":"ppc64le"}`: "unsupported stemcell architecture",
				`{"architecture":"armv8"}`:   "unsupported stemcell architecture",
				`{"architecture":42}`:        "Parsing stemcell cloud properties",
				`not json`:                   "Parsing stemcell cloud properties",
			} {
				importer.ImportFromPathArg = ""
				_, err := stemcells.CreateStemcell("/path/to/image", apiv1.CloudPropsImpl{RawMessage: json.RawMessage(props)})
				Expect(err).To(MatchError(ContainSubstring(want)), props)
				Expect(importer.ImportFromPathArg).To(BeEmpty(), "nothing imported for %s", props)
			}
		})

		It("returns error when import fails", func() {
			importer.ImportErr = errors.New("import failed")

			_, err := stemcells.CreateStemcell("/path/to/image", apiv1.CloudPropsImpl{})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("import failed"))
		})
	})

	Describe("DeleteStemcell", func() {
		It("finds and deletes stemcell", func() {
			fakeStemcell := stemcellfakes.NewFakeStemcell("sc-abc")
			finder.FindResult = fakeStemcell

			err := stemcells.DeleteStemcell(apiv1.NewStemcellCID("sc-abc"))
			Expect(err).ToNot(HaveOccurred())
			Expect(finder.FindArg.AsString()).To(Equal("sc-abc"))
		})

		It("returns error when finder fails", func() {
			finder.FindErr = errors.New("not found")

			err := stemcells.DeleteStemcell(apiv1.NewStemcellCID("sc-missing"))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("not found"))
		})

		It("returns error when delete fails", func() {
			fakeStemcell := stemcellfakes.NewFakeStemcell("sc-abc")
			fakeStemcell.DeleteErr = errors.New("delete failed")
			finder.FindResult = fakeStemcell

			err := stemcells.DeleteStemcell(apiv1.NewStemcellCID("sc-abc"))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("delete failed"))
		})
	})
})
