package vm_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"

	bdisk "bosh-libvirt-cpi/disk"
	driverfakes "bosh-libvirt-cpi/driver/fakes"
	stemcellfakes "bosh-libvirt-cpi/stemcell/fakes"
	"bosh-libvirt-cpi/vm"
)

var _ = Describe("vm.Factory with VirtualBox disks", func() {
	var (
		commands []string
		cloneErr error
		builder  *driverfakes.FakeDomainBuilder
		factory  vm.Factory
	)

	BeforeEach(func() {
		commands, cloneErr = nil, nil
		logger := boshlog.NewLogger(boshlog.LevelNone)
		runner := &driverfakes.FakeRunner{ExecuteFunc: func(path string, args ...string) (string, int, error) {
			commands = append(commands, path+" "+strings.Join(args, " "))
			if path == "VBoxManage" && args[0] == "clonemedium" {
				return "", 0, cloneErr
			}
			return "", 0, nil
		}}
		drv := &driverfakes.FakeDriver{LookupDomainErr: errors.New("domain not found"), IsMissingDomainErrResult: true}
		builder = &driverfakes.FakeDomainBuilder{BuildDomainXML: "<domain/>", DiskImageFormatResult: "vmdk"}
		factory = vm.NewFactory(
			vm.FactoryOpts{DirPath: "/store/vms"},
			&stubVMUUIDGen{result: "1"},
			drv,
			runner,
			builder,
			bdisk.NewFactory("/store/disks", &stubDiskUUIDGen{result: "d"}, drv, runner, logger),
			apiv1.AgentOptions{Mbus: "nats://localhost:4222"},
			apiv1.NewStemcellAPIVersion(&stubCallContext{version: 2}),
			logger,
		)
	})

	create := func() error {
		stemcell := stemcellfakes.NewFakeStemcell("sc-1")
		stemcell.ImagePathResult = "/store/stemcells/sc-1/image.vmdk"
		_, err := factory.Create(apiv1.NewAgentID("agent-1"), stemcell,
			apiv1.CloudPropsImpl{RawMessage: json.RawMessage("{}")}, apiv1.Networks{}, apiv1.NewVMEnv(nil))
		return err
	}
	root := filepath.Join("/store/vms", "vm-1", "root.vmdk")

	It("boots each VM from its own clone of the stemcell disk", func() {
		Expect(create()).To(Succeed())
		Expect(commands).To(ContainElement("VBoxManage clonemedium disk /store/stemcells/sc-1/image.vmdk " + root + " --format VMDK"))
		Expect(builder.BuildDomainDisks.RootDisk).To(Equal(root))
	})

	It("fails when the stemcell disk cannot be cloned", func() {
		cloneErr = errors.New("clone failed")
		Expect(create()).To(MatchError(ContainSubstring("clone failed")))
	})

	It("unregisters the cloned disk before deleting the VM's files", func() {
		v, err := factory.Find(apiv1.NewVMCID("vm-1"))
		Expect(err).ToNot(HaveOccurred())
		Expect(v.Delete()).To(Succeed())
		Expect(commands).To(Equal([]string{
			"VBoxManage closemedium disk " + root,
			"rm -rf /store/vms/vm-1",
		}))
	})
})
