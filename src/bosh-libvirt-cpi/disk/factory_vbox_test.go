package disk_test

import (
	"strings"

	boshlog "github.com/cloudfoundry/bosh-utils/logger"
	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	"bosh-libvirt-cpi/disk"
	driverfakes "bosh-libvirt-cpi/driver/fakes"
)

type fixedUUID struct{}

func (fixedUUID) Generate() (string, error) { return "v", nil }

var _ = Describe("disk.Factory for VirtualBox", func() {
	It("creates native VMDK disks and leaves them unregistered", func() {
		var commands []string
		runner := &driverfakes.FakeRunner{ExecuteFunc: func(path string, args ...string) (string, int, error) {
			commands = append(commands, path+" "+strings.Join(args, " "))
			return "", 0, nil
		}}
		factory := disk.NewFactory("/disks", fixedUUID{}, &driverfakes.FakeDriver{}, runner,
			boshlog.NewLogger(boshlog.LevelNone)).WithVMDK()

		d, err := factory.Create(100)
		Expect(err).ToNot(HaveOccurred())
		Expect(commands).To(Equal([]string{
			"mkdir -p /disks/disk-v",
			"VBoxManage createmedium disk --filename /disks/disk-v/disk.img --size 100 --format VMDK",
			"VBoxManage closemedium disk /disks/disk-v/disk.img",
		}))
		Expect(d.Format()).To(Equal("vmdk"))
	})
})
