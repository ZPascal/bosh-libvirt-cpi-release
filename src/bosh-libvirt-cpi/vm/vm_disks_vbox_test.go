package vm_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"
	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	bdisk "bosh-libvirt-cpi/disk"
	driverfakes "bosh-libvirt-cpi/driver/fakes"
	"bosh-libvirt-cpi/vm"
)

var _ = Describe("VirtualBox persistent disks", func() {
	const image = "/store/disks/disk-p/disk.img"

	var (
		commands  []string
		ports     []string // media on the SATA ports
		infoErr   error
		attachErr error
		vmState   string
		runner    *driverfakes.FakeRunner
		drv       *driverfakes.FakeDriver
		subject   vm.VM
		disk      bdisk.Disk
	)

	BeforeEach(func() {
		commands, infoErr, attachErr, vmState = nil, nil, nil, "running"
		ports = []string{"none", "none", "none", "none"}
		logger := boshlog.NewLogger(boshlog.LevelNone)
		runner = &driverfakes.FakeRunner{ExecuteFunc: func(path string, args ...string) (string, int, error) {
			commands = append(commands, path+" "+strings.Join(args, " "))
			if path == "ls" {
				if _, recorded := runner.PutContents["/store/vms/vm-1/disk-p-disk-attachment.json"]; recorded {
					return "disk-p-disk-attachment.json\n", 0, nil
				}
				return "", 0, nil
			}
			if path == "VBoxManage" && args[0] == "showvminfo" {
				out := "name=\"vm-1\"\nVMState=\"" + vmState + "\"\n\"SCSI Controller-0-0\"=\"/store/vms/vm-1/root.vmdk\"\n"
				for i, medium := range ports {
					out += fmt.Sprintf("\"SATA-%d-0\"=\"%s\"\n", i, medium)
				}
				return out, 0, infoErr
			}
			if path == "VBoxManage" && args[0] == "storageattach" {
				return "", 0, attachErr
			}
			return "", 0, nil
		}}
		drv = &driverfakes.FakeDriver{LookupDomainErr: errors.New("domain not found"), IsMissingDomainErrResult: true}
		runner.GetFunc = func(path string) ([]byte, error) {
			if path == "/store/vms/vm-1/env.json" {
				return []byte("{}"), nil
			}
			return runner.PutContents[path], nil
		}
		builder := &driverfakes.FakeDomainBuilder{DiskImageFormatResult: "vmdk"}
		subject = vm.NewVMImpl(apiv1.NewVMCID("vm-1"), vm.NewStore("/store/vms/vm-1", runner),
			apiv1.NewStemcellAPIVersion(&stubCallContext{version: 2}), drv, builder, logger)
		disk = bdisk.NewDiskImpl(apiv1.NewDiskCID("disk-p"), "/store/disks/disk-p", runner, logger)
	})

	record := "/store/vms/vm-1/disk-p-disk-attachment.json"
	hintJSON := func(hint apiv1.DiskHint) string {
		b, err := json.Marshal(hint)
		Expect(err).ToNot(HaveOccurred())
		return string(b)
	}
	attach := "VBoxManage storageattach vm-1 --storagectl SATA --device 0 --type hdd "

	It("attaches to the first free port and hints that port's serial", func() {
		ports[0] = "/store/disks/disk-other/disk.img"
		hint, err := subject.AttachDisk(disk)
		Expect(err).ToNot(HaveOccurred())
		Expect(commands).To(ContainElement(attach + "--port 1 --medium " + image))
		Expect(hintJSON(hint)).To(MatchJSON(`{"id":"BOSHSATA1"}`))
		Expect(runner.PutContents[record]).To(ContainSubstring(image))
	})

	attachesColdTo := func(state string) {
		It("marks the disk hot-pluggable when the VM is "+state, func() {
			vmState = state
			_, err := subject.AttachDisk(disk)
			Expect(err).ToNot(HaveOccurred())
			Expect(commands).To(ContainElement(attach + "--port 0 --medium " + image + " --hotpluggable on"))
		})
	}
	// Otherwise it can't be unplugged once the VM runs.
	attachesColdTo("poweroff")
	attachesColdTo("aborted")

	It("does not attach a disk a second time", func() {
		ports[2] = image
		hint, err := subject.AttachDisk(disk)
		Expect(err).ToNot(HaveOccurred())
		Expect(hintJSON(hint)).To(MatchJSON(`{"id":"BOSHSATA2"}`))
		Expect(commands).ToNot(ContainElement(HavePrefix("VBoxManage storageattach")))
	})

	It("fails when every port is taken", func() {
		ports = []string{"a", "b", "c", "d"}
		_, err := subject.AttachDisk(disk)
		Expect(err).To(MatchError(ContainSubstring("No free SATA port")))
	})

	It("records nothing when attaching fails", func() {
		attachErr = errors.New("attach failed")
		_, err := subject.AttachDisk(disk)
		Expect(err).To(MatchError(ContainSubstring("attach failed")))
		Expect(runner.PutContents).ToNot(HaveKey(record))
	})

	It("detaches from the port holding the disk and forgets the medium", func() {
		ports[3] = image
		Expect(subject.DetachDisk(disk)).To(Succeed())
		Expect(commands).To(ContainElements(
			attach+"--port 3 --medium none",
			"VBoxManage closemedium disk "+image,
			"rm -rf "+record,
		))
	})

	It("keeps the record when detaching fails", func() {
		ports[0] = image
		attachErr = errors.New("detach failed")
		Expect(subject.DetachDisk(disk)).To(MatchError(ContainSubstring("detach failed")))
		Expect(commands).ToNot(ContainElement("rm -rf " + record))
	})

	It("detaches from a VM that no longer exists", func() {
		infoErr = errors.New("Could not find a registered machine")
		Expect(subject.DetachDisk(disk)).To(Succeed())
		Expect(commands).To(ContainElement("rm -rf " + record))
	})

	It("fails to detach when the VM exists but cannot be inspected", func() {
		infoErr, drv.LookupDomainErr, drv.IsMissingDomainErrResult = errors.New("boom"), nil, false
		drv.LookupDomainDom = &driverfakes.FakeDomain{}
		Expect(subject.DetachDisk(disk)).To(MatchError(ContainSubstring("boom")))
	})

	It("releases the disk, but keeps its image, when the VM is deleted", func() {
		Expect(runner.Put(record, []byte(`{"ID":"disk-p","Path":"`+image+`"}`))).To(Succeed())
		Expect(subject.Delete()).To(Succeed())
		Expect(commands).To(ContainElement("VBoxManage closemedium disk " + image))
		Expect(commands).ToNot(ContainElement(ContainSubstring("rm -rf /store/disks")))
	})
})
