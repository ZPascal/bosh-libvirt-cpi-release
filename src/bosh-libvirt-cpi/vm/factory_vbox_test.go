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
		commands    []string
		cloneErr    error
		firmwareErr error
		listing     string
		runner      *driverfakes.FakeRunner
		drv         *driverfakes.FakeDriver
		builder     *driverfakes.FakeDomainBuilder
		factory     vm.Factory
	)

	BeforeEach(func() {
		commands, cloneErr, firmwareErr, listing = nil, nil, nil, ""
		logger := boshlog.NewLogger(boshlog.LevelNone)
		runner = &driverfakes.FakeRunner{ExecuteFunc: func(path string, args ...string) (string, int, error) {
			commands = append(commands, path+" "+strings.Join(args, " "))
			if path == "VBoxManage" && args[0] == "clonemedium" {
				return "", 0, cloneErr
			}
			if path == "VBoxManage" && args[0] == "modifyvm" {
				return "", 0, firmwareErr
			}
			if path == "ls" {
				return listing, 0, nil
			}
			return "", 0, nil
		}}
		drv = &driverfakes.FakeDriver{LookupDomainErr: errors.New("domain not found"), IsMissingDomainErrResult: true}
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

	It("gives the VM EFI firmware, which vSphere stemcells need to boot", func() {
		Expect(create()).To(Succeed())
		Expect(commands).To(ContainElement("VBoxManage modifyvm vm-1 --firmware efi"))
	})

	It("fails when the firmware cannot be set", func() {
		firmwareErr = errors.New("modifyvm failed")
		Expect(create()).To(MatchError(ContainSubstring("modifyvm failed")))
		Expect(commands).To(ContainElement("rm -rf /store/disks/disk-d"))
	})

	It("adds SATA ports with known serials for persistent disks", func() {
		Expect(create()).To(Succeed())
		Expect(commands).To(ContainElements(
			"VBoxManage storagectl vm-1 --name SATA --add sata --controller IntelAhci --portcount 4 --bootable off",
			"VBoxManage setextradata vm-1 VBoxInternal/Devices/ahci/0/Config/Port0/SerialNumber BOSHSATA0",
			"VBoxManage setextradata vm-1 VBoxInternal/Devices/ahci/0/Config/Port3/SerialNumber BOSHSATA3",
		))
	})

	It("fails when the stemcell disk cannot be cloned", func() {
		cloneErr = errors.New("clone failed")
		Expect(create()).To(MatchError(ContainSubstring("clone failed")))
	})

	It("unregisters the cloned disk and settings ISO before deleting the VM's files", func() {
		v, err := factory.Find(apiv1.NewVMCID("vm-1"))
		Expect(err).ToNot(HaveOccurred())
		Expect(v.Delete()).To(Succeed())
		Expect(commands).To(ContainElements(
			"VBoxManage closemedium disk "+root,
			"VBoxManage closemedium dvd /store/vms/vm-1/env.iso",
		))
		Expect(commands[len(commands)-1]).To(Equal("rm -rf /store/vms/vm-1"))
	})

	It("deletes ephemeral disks with the VM but keeps persistent ones", func() {
		listing = "disk-e-disk-attachment.json\ndisk-p-disk-attachment.json\n"
		Expect(runner.Put("/store/vms/vm-1/disk-e-disk-attachment.json",
			[]byte(`{"ID":"disk-e","Ephemeral":true,"Path":"/store/disks/disk-e/disk.img"}`))).To(Succeed())
		runner.GetFunc = func(path string) ([]byte, error) {
			return runner.PutContents[path], nil
		}
		Expect(runner.Put("/store/vms/vm-1/disk-p-disk-attachment.json",
			[]byte(`{"ID":"disk-p","Path":"/store/disks/disk-p/disk.img"}`))).To(Succeed())

		v, err := factory.Find(apiv1.NewVMCID("vm-1"))
		Expect(err).ToNot(HaveOccurred())
		Expect(v.Delete()).To(Succeed())
		Expect(commands).To(ContainElements("VBoxManage closemedium disk /store/disks/disk-e/disk.img", "rm -rf /store/disks/disk-e"))
		Expect(commands).To(ContainElement("VBoxManage closemedium disk /store/disks/disk-p/disk.img"))
		Expect(commands).ToNot(ContainElement("rm -rf /store/disks/disk-p"))
	})

	It("deletes a VM whose attachment record is truncated", func() {
		listing = "disk-p-disk-attachment.json\n"
		runner.GetFunc = func(string) ([]byte, error) { return nil, nil }

		v, err := factory.Find(apiv1.NewVMCID("vm-1"))
		Expect(err).ToNot(HaveOccurred())
		Expect(v.Delete()).To(Succeed())
		Expect(commands[len(commands)-1]).To(Equal("rm -rf /store/vms/vm-1"))
	})

	It("removes the ephemeral disk when create fails", func() {
		drv.DefineDomainErr = errors.New("define failed")
		Expect(create()).ToNot(Succeed())
		Expect(commands).To(ContainElement("rm -rf /store/disks/disk-d"))
	})

	Describe("agent settings", func() {
		settings := func() string {
			iso := runner.PutContents["/store/vms/vm-1/env.iso"]
			Expect(iso).ToNot(BeEmpty(), "env.iso was never written")
			return string(iso)
		}

		It("boots with them in the CD-ROM", func() {
			Expect(create()).To(Succeed())
			Expect(builder.BuildDomainDisks.ConfigISO).To(Equal("/store/vms/vm-1/env.iso"))
			Expect(settings()).To(ContainSubstring(`"system":"0"`))
			Expect(settings()).To(ContainSubstring(`"ephemeral":"1"`))
			Expect(settings()).To(ContainSubstring(`"blobstore"`))
			Expect(settings()).To(ContainSubstring(`"cert"`))
		})

		It("matches the network to the VM's MAC address", func() {
			networks := apiv1.Networks{"default": apiv1.NewNetwork(apiv1.NetworkOpts{Type: "manual", IP: "192.168.56.10", Netmask: "255.255.255.0"})}
			stemcell := stemcellfakes.NewFakeStemcell("sc-1")
			_, err := factory.Create(apiv1.NewAgentID("agent-1"), stemcell,
				apiv1.CloudPropsImpl{RawMessage: json.RawMessage("{}")}, networks, apiv1.NewVMEnv(nil))
			Expect(err).ToNot(HaveOccurred())
			Expect(builder.BuildDomainProps.MAC).To(MatchRegexp("^08:00:27(:[0-9a-f]{2}){3}$"))
			Expect(settings()).To(ContainSubstring(`"mac":"` + builder.BuildDomainProps.MAC + `"`))
		})
	})
})
