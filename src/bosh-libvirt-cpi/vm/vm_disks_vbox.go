package vm

import (
	"fmt"
	"strconv"
	"strings"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	bosherr "github.com/cloudfoundry/bosh-utils/errors"

	bdisk "bosh-libvirt-cpi/disk"
)

// Persistent disks go on SATA, the only bus VirtualBox can hot-plug. libvirt
// can't drive it, so this uses VBoxManage.
const (
	vboxSATAName = "SATA"
	// Each port is a SCSI host in the guest, and the agent picks the wrong
	// system disk once host numbers reach 10.
	vboxSATAPorts = 4
	// How showvminfo reports a free port.
	vboxPortEmpty   = "none"
	vboxPortEjected = "emptydrive"
)

// vboxSATASerial is the serial the agent finds a port's disk by.
func vboxSATASerial(port int) string {
	return "BOSHSATA" + strconv.Itoa(port)
}

// addVBoxDiskPorts adds the SATA ports to a powered-off VM.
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

// vboxInfo returns what showvminfo reports about the VM.
func (vm VMImpl) vboxInfo() (map[string]string, error) {
	out, _, err := vm.store.runner.Execute("VBoxManage", "showvminfo", vm.cid.AsString(), "--machinereadable")
	if err != nil {
		return nil, bosherr.WrapErrorf(err, "Listing the VM's disks: %s", out)
	}

	info := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if key, value, found := strings.Cut(strings.TrimSpace(line), "="); found {
			info[strings.Trim(key, `"`)] = strings.Trim(value, `"`)
		}
	}
	return info, nil
}

// vboxPorts returns the medium on each SATA port, indexed by port.
func vboxPorts(info map[string]string) []string {
	var ports []string
	for port := 0; port < vboxSATAPorts; port++ {
		medium, found := info[fmt.Sprintf("%s-%d-0", vboxSATAName, port)]
		if !found {
			break
		}
		ports = append(ports, medium)
	}
	return ports
}

func (vm VMImpl) setVBoxPort(port int, medium string, flags ...string) error {
	args := append([]string{"storageattach", vm.cid.AsString(),
		"--storagectl", vboxSATAName, "--device", "0", "--type", "hdd",
		"--port", strconv.Itoa(port), "--medium", medium}, flags...)
	out, _, err := vm.store.runner.Execute("VBoxManage", args...)
	if err != nil {
		return bosherr.WrapErrorf(err, "Changing SATA port %d: %s", port, out)
	}
	return nil
}

// attachVBoxDisk puts the disk on a free port, if it isn't on one, and returns
// the agent's hint for it.
func (vm VMImpl) attachVBoxDisk(disk bdisk.Disk) (apiv1.DiskHint, error) {
	info, err := vm.vboxInfo()
	if err != nil {
		return apiv1.DiskHint{}, err
	}
	ports := vboxPorts(info)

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

	// A disk attached to a stopped VM has to be marked, or it can't be unplugged
	// once the VM runs. A running VM rejects the flag and marks it itself.
	var flags []string
	if state := info["VMState"]; state == "poweroff" || state == "aborted" {
		flags = []string{"--hotpluggable", "on"}
	}
	if err := vm.setVBoxPort(free, disk.ImagePath(), flags...); err != nil {
		return apiv1.DiskHint{}, err
	}
	return vboxDiskHint(free), nil
}

func vboxDiskHint(port int) apiv1.DiskHint {
	return apiv1.NewDiskHintFromMap(map[string]interface{}{"id": vboxSATASerial(port)})
}

// detachVBoxDisk unplugs the disk and removes it from VirtualBox's registry.
func (vm VMImpl) detachVBoxDisk(disk bdisk.Disk) error {
	info, err := vm.vboxInfo()
	if err != nil {
		// Nothing to unplug if the VM is gone.
		if _, lookupErr := vm.driver.LookupDomain(vm.cid.AsString()); !vm.driver.IsMissingDomainErr(lookupErr) {
			return err
		}
	}

	for port, medium := range vboxPorts(info) {
		if medium == disk.ImagePath() {
			if err := vm.setVBoxPort(port, vboxPortEmpty); err != nil {
				return err
			}
		}
	}

	vm.closeMedium("disk", disk.ImagePath())
	return nil
}
