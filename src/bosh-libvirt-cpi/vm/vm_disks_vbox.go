package vm

import (
	"fmt"
	"strconv"
	"strings"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	bosherr "github.com/cloudfoundry/bosh-utils/errors"

	bdisk "bosh-libvirt-cpi/disk"
)

// Persistent disks of a VirtualBox VM go on a SATA controller, the only one
// VirtualBox can hot-plug. It is driven through VBoxManage because libvirt's
// VirtualBox driver cannot.
const (
	vboxSATAName = "SATA"
	// vboxSATAPorts stays small: each port is a SCSI host in the guest, and the
	// agent picks the system disk's host wrongly once host numbers reach 10.
	vboxSATAPorts = 4
	// vboxPortEmpty and vboxPortEjected are how showvminfo reports a free port.
	vboxPortEmpty   = "none"
	vboxPortEjected = "emptydrive"
)

// vboxSATASerial is the disk serial the guest sees on a port. The agent finds a
// persistent disk by it, under /dev/disk/by-id.
func vboxSATASerial(port int) string {
	return "BOSHSATA" + strconv.Itoa(port)
}

// addVBoxDiskPorts gives a powered-off VM the ports persistent disks attach to.
func (vm VMImpl) addVBoxDiskPorts() error {
	vmID := vm.cid.AsString()
	commands := [][]string{{"storagectl", vmID, "--name", vboxSATAName, "--add", "sata",
		"--controller", "IntelAhci", "--portcount", strconv.Itoa(vboxSATAPorts), "--bootable", "off"}}
	for port := 0; port < vboxSATAPorts; port++ {
		key := fmt.Sprintf("VBoxInternal/Devices/ahci/0/Config/Port%d/SerialNumber", port)
		commands = append(commands, []string{"setextradata", vmID, key, vboxSATASerial(port)})
	}

	for _, args := range commands {
		if out, _, err := vm.store.runner.Execute("VBoxManage", args...); err != nil {
			return bosherr.WrapErrorf(err, "Adding persistent disk ports: %s", out)
		}
	}
	return nil
}

// vboxPorts returns the medium on each SATA port, indexed by port.
func (vm VMImpl) vboxPorts() ([]string, error) {
	out, _, err := vm.store.runner.Execute("VBoxManage", "showvminfo", vm.cid.AsString(), "--machinereadable")
	if err != nil {
		return nil, bosherr.WrapErrorf(err, "Listing the VM's disks: %s", out)
	}

	media := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if key, value, found := strings.Cut(strings.TrimSpace(line), "="); found {
			media[strings.Trim(key, `"`)] = strings.Trim(value, `"`)
		}
	}

	var ports []string
	for port := 0; port < vboxSATAPorts; port++ {
		medium, found := media[fmt.Sprintf("%s-%d-0", vboxSATAName, port)]
		if !found {
			break
		}
		ports = append(ports, medium)
	}
	return ports, nil
}

func (vm VMImpl) setVBoxPort(port int, medium string) error {
	out, _, err := vm.store.runner.Execute("VBoxManage", "storageattach", vm.cid.AsString(),
		"--storagectl", vboxSATAName, "--device", "0", "--type", "hdd",
		"--port", strconv.Itoa(port), "--medium", medium)
	if err != nil {
		return bosherr.WrapErrorf(err, "Changing SATA port %d: %s", port, out)
	}
	return nil
}

// attachVBoxDisk plugs the disk into a free port, unless it is on one already,
// and returns the hint the agent finds it by.
func (vm VMImpl) attachVBoxDisk(disk bdisk.Disk) (apiv1.DiskHint, error) {
	ports, err := vm.vboxPorts()
	if err != nil {
		return apiv1.DiskHint{}, err
	}

	free := -1
	for port, medium := range ports {
		if medium == disk.ImagePath() {
			return vboxDiskHint(port), nil
		}
		if free < 0 && (medium == vboxPortEmpty || medium == vboxPortEjected) {
			free = port
		}
	}
	if free < 0 {
		return apiv1.DiskHint{}, bosherr.Errorf(
			"No free SATA port for another persistent disk (VM has %d; recreate it if it has none)", len(ports))
	}

	if err := vm.setVBoxPort(free, disk.ImagePath()); err != nil {
		return apiv1.DiskHint{}, err
	}
	return vboxDiskHint(free), nil
}

func vboxDiskHint(port int) apiv1.DiskHint {
	return apiv1.NewDiskHintFromMap(map[string]interface{}{"id": vboxSATASerial(port)})
}

// detachVBoxDisk unplugs the disk, if the VM still has it, and drops it from
// VirtualBox's media registry.
func (vm VMImpl) detachVBoxDisk(disk bdisk.Disk) error {
	ports, err := vm.vboxPorts()
	if err != nil {
		// A VM that is already gone has nothing left to unplug.
		if _, lookupErr := vm.driver.LookupDomain(vm.cid.AsString()); !vm.driver.IsMissingDomainErr(lookupErr) {
			return err
		}
	}

	for port, medium := range ports {
		if medium == disk.ImagePath() {
			if err := vm.setVBoxPort(port, vboxPortEmpty); err != nil {
				return err
			}
		}
	}

	vm.closeMedium("disk", disk.ImagePath())
	return nil
}
