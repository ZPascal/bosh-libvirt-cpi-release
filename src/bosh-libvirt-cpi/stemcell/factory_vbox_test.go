package stemcell_test

import (
	"os"
	"strings"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"
	boshsys "github.com/cloudfoundry/bosh-utils/system"

	driverfakes "bosh-libvirt-cpi/driver/fakes"
	"bosh-libvirt-cpi/stemcell"
)

type fixedUUID struct{}

func (fixedUUID) Generate() (string, error) { return "1", nil }

var _ = Describe("stemcell.Factory with VirtualBox", func() {
	var (
		commands []string
		found    string
		dir      string
		factory  stemcell.Factory
	)

	BeforeEach(func() {
		var err error
		dir, err = os.MkdirTemp("", "stemcell-vbox-test")
		Expect(err).ToNot(HaveOccurred())
		commands, found = nil, dir+"/sc-1/unpacked/image-disk1.vmdk\n"
		logger := boshlog.NewLogger(boshlog.LevelNone)
		runner := &driverfakes.FakeRunner{ExecuteFunc: func(path string, args ...string) (string, int, error) {
			commands = append(commands, path+" "+strings.Join(args, " "))
			if path == "find" {
				return found, 0, nil
			}
			return "", 0, nil
		}}
		factory = stemcell.NewFactory(
			stemcell.FactoryOpts{DirPath: dir},
			&driverfakes.FakeDriver{}, &driverfakes.FakeDomainBuilder{DiskImageFormatResult: "vmdk"},
			runner, boshsys.NewOsFileSystem(logger), fixedUUID{}, nil, logger)
	})

	AfterEach(func() { Expect(os.RemoveAll(dir)).To(Succeed()) })

	It("unpacks the vSphere image and converts its disk", func() {
		s, err := factory.ImportFromPath("/tmp/image", "")
		Expect(err).ToNot(HaveOccurred())
		Expect(s.ID()).To(Equal(apiv1.NewStemcellCID("sc-1")))
		Expect(commands).To(ContainElement("tar -xzf " + dir + "/sc-1/image.tgz -C " + dir + "/sc-1/unpacked"))
		Expect(commands).To(ContainElement("VBoxManage clonemedium disk " + dir + "/sc-1/unpacked/image-disk1.vmdk " + dir + "/sc-1/image.vmdk --format VMDK"))
		Expect(commands).To(ContainElement("VBoxManage closemedium disk " + dir + "/sc-1/unpacked/image-disk1.vmdk"))
		Expect(commands).To(ContainElement("rm -rf " + dir + "/sc-1/unpacked"))
	})

	It("needs no store directory on the CPI's own machine", func() {
		// A Director's CPI reaches the store over SSH.
		Expect(os.WriteFile(dir+"/file", nil, 0600)).To(Succeed())
		logger := boshlog.NewLogger(boshlog.LevelNone)
		factory = stemcell.NewFactory(
			stemcell.FactoryOpts{DirPath: dir + "/file/stemcells"},
			&driverfakes.FakeDriver{}, &driverfakes.FakeDomainBuilder{DiskImageFormatResult: "vmdk"},
			&driverfakes.FakeRunner{ExecuteFunc: func(path string, args ...string) (string, int, error) {
				return "/disk.vmdk\n", 0, nil
			}},
			boshsys.NewOsFileSystem(logger), fixedUUID{}, nil, logger)

		_, err := factory.ImportFromPath("/tmp/image", "")
		Expect(err).ToNot(HaveOccurred())
	})

	It("fails when the image holds no disk", func() {
		found = ""
		_, err := factory.ImportFromPath("/tmp/image", "")
		Expect(err).To(MatchError(ContainSubstring("no .vmdk")))
	})

	It("unregisters the disk before deleting the stemcell", func() {
		s, err := factory.Find(apiv1.NewStemcellCID("sc-1"))
		Expect(err).ToNot(HaveOccurred())
		Expect(s.Delete()).To(Succeed())
		Expect(commands).To(Equal([]string{
			"VBoxManage closemedium disk " + dir + "/sc-1/image.vmdk",
			"rm -rf " + dir + "/sc-1",
		}))
	})
})
