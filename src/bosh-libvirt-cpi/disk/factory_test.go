package disk_test

import (
	"errors"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"

	"bosh-libvirt-cpi/disk"
	driverfakes "bosh-libvirt-cpi/driver/fakes"
)

type stubUUIDGen struct {
	result string
	err    error
}

func (g *stubUUIDGen) Generate() (string, error) { return g.result, g.err }

var _ = Describe("disk.Factory", func() {
	var (
		uuidGen *stubUUIDGen
		runner  *driverfakes.FakeRunner
		d       *driverfakes.FakeDriver
		factory disk.Factory
		logger  boshlog.Logger
		tmpDir  string
	)

	BeforeEach(func() {
		var err error
		tmpDir, err = os.MkdirTemp("", "disk-factory-test")
		Expect(err).ToNot(HaveOccurred())

		logger = boshlog.NewLogger(boshlog.LevelNone)
		uuidGen = &stubUUIDGen{result: "abc-123"}
		runner = &driverfakes.FakeRunner{}
		d = &driverfakes.FakeDriver{}
		factory = disk.NewFactory(filepath.Join(tmpDir, "disks"), uuidGen, d, runner, logger)
	})

	AfterEach(func() {
		_ = os.RemoveAll(tmpDir)
	})

	Describe("CreateFormat", func() {
		It("creates a VMDK with qemu-img for VirtualBox and records it", func() {
			var calls [][]string
			runner.ExecuteFunc = func(name string, args ...string) (string, int, error) {
				calls = append(calls, append([]string{name}, args...))
				return "", 0, nil
			}
			dk, err := factory.CreateFormat(1024, "vmdk")
			Expect(err).ToNot(HaveOccurred())
			Expect(calls).To(ContainElement([]string{"qemu-img", "create", "-f", "vmdk", dk.ImagePath(), "1024M"}))
			Expect(runner.PutContents).To(HaveKeyWithValue(filepath.Join(dk.Path(), "format"), []byte("vmdk")))
			Expect(dk.Format()).To(Equal("vmdk"))
		})

		It("fails without qemu-img rather than give VirtualBox a raw image", func() {
			var calls [][]string
			runner.ExecuteFunc = func(name string, args ...string) (string, int, error) {
				calls = append(calls, append([]string{name}, args...))
				if name == "qemu-img" {
					return "qemu-img: not found", 127, errors.New("exit 127")
				}
				return "", 0, nil
			}
			_, err := factory.CreateFormat(1024, "vmdk")
			Expect(err).To(MatchError(ContainSubstring("VirtualBox needs qemu-img on the libvirt host")))
			for _, c := range calls {
				Expect(c[0]).ToNot(Equal("dd"))
			}
			// The disk's directory is not left behind: nobody knows its id.
			Expect(calls).To(ContainElement([]string{"rm", "-rf", filepath.Join(tmpDir, "disks", "disk-abc-123")}))
		})

		It("rejects formats it can't create", func() {
			_, err := factory.CreateFormat(1024, "vdi")
			Expect(err).To(MatchError(ContainSubstring("Unsupported disk image format 'vdi'")))
		})
	})

	Describe("Create", func() {
		It("returns disk with ID prefixed 'disk-' and correct paths", func() {
			dk, err := factory.Create(1024)
			Expect(err).ToNot(HaveOccurred())
			Expect(dk.ID().AsString()).To(Equal("disk-abc-123"))
			Expect(dk.Path()).To(Equal(filepath.Join(tmpDir, "disks", "disk-abc-123")))
			Expect(dk.ImagePath()).To(Equal(filepath.Join(tmpDir, "disks", "disk-abc-123", "disk.img")))
		})

		It("records qcow2 when qemu-img creates the image", func() {
			dk, err := factory.Create(1024)
			Expect(err).ToNot(HaveOccurred())
			Expect(runner.PutContents).To(HaveKeyWithValue(filepath.Join(dk.Path(), "format"), []byte("qcow2")))
		})

		It("records raw when it falls back to dd", func() {
			runner.ExecuteFunc = func(name string, args ...string) (string, int, error) {
				if name == "qemu-img" {
					return "", 127, errors.New("qemu-img: not found")
				}
				return "", 0, nil
			}
			dk, err := factory.Create(1024)
			Expect(err).ToNot(HaveOccurred())
			Expect(runner.PutContents).To(HaveKeyWithValue(filepath.Join(dk.Path(), "format"), []byte("raw")))
		})

		It("returns error when UUID generation fails", func() {
			uuidGen.err = errors.New("uuid failure")
			_, err := factory.Create(1024)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("Generating disk id"))
		})
	})

	Describe("Find", func() {
		It("returns disk with the given CID", func() {
			dk, err := factory.Find(apiv1.NewDiskCID("disk-xyz"))
			Expect(err).ToNot(HaveOccurred())
			Expect(dk.ID().AsString()).To(Equal("disk-xyz"))
			Expect(dk.Path()).To(Equal(filepath.Join(tmpDir, "disks", "disk-xyz")))
		})
	})
})
