package driver

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	libvirt "libvirt.org/go/libvirt"
)

// isDeviceMissing reports whether a detach failed because the device is no
// longer in the domain (e.g. a retried detach_disk after an earlier detach
// already removed it). Newer libvirt returns VIR_ERR_DEVICE_MISSING; older
// versions report "operation failed: disk vdX not found".
func isDeviceMissing(err error) bool {
	var lverr libvirt.Error
	if !errors.As(err, &lverr) {
		return false
	}
	if lverr.Code == libvirt.ERR_DEVICE_MISSING {
		return true
	}
	return lverr.Code == libvirt.ERR_OPERATION_FAILED && strings.Contains(lverr.Message, "not found")
}

type diskTargetXML struct {
	Target struct {
		Dev string `xml:"dev,attr"`
	} `xml:"target"`
}

// diskTargetFromXML returns the <target dev> of a <disk> device, or "".
func diskTargetFromXML(deviceXML string) string {
	var d struct {
		XMLName xml.Name `xml:"disk"`
		diskTargetXML
	}
	if err := xml.Unmarshal([]byte(deviceXML), &d); err != nil {
		return ""
	}
	return d.Target.Dev
}

// domainDiskTargets returns the <target dev> of every disk in the domain XML.
func domainDiskTargets(domainXML string) ([]string, error) {
	var dom struct {
		Disks []diskTargetXML `xml:"devices>disk"`
	}
	if err := xml.Unmarshal([]byte(domainXML), &dom); err != nil {
		return nil, err
	}
	targets := make([]string, 0, len(dom.Disks))
	for _, d := range dom.Disks {
		targets = append(targets, d.Target.Dev)
	}
	return targets, nil
}

// domainHasTarget reports whether the domain XML still has a disk at target.
func domainHasTarget(domainXML, target string) bool {
	targets, err := domainDiskTargets(domainXML)
	if err != nil {
		return false
	}
	for _, t := range targets {
		if t == target {
			return true
		}
	}
	return false
}

// hostFromCapabilities returns the host CPU architecture from
// <capabilities><host><cpu><arch> and whether a <guest> of that architecture
// offers <domain type='kvm'>.
func hostFromCapabilities(capsXML string) (Host, error) {
	var caps struct {
		Arch   string `xml:"host>cpu>arch"`
		Guests []struct {
			OSType string `xml:"os_type"`
			Arch   struct {
				Name    string `xml:"name,attr"`
				Domains []struct {
					Type string `xml:"type,attr"`
				} `xml:"domain"`
			} `xml:"arch"`
		} `xml:"guest"`
	}
	if err := xml.Unmarshal([]byte(capsXML), &caps); err != nil {
		return Host{}, fmt.Errorf("parsing libvirt capabilities: %w", err)
	}
	host := Host{Arch: strings.TrimSpace(caps.Arch)}
	if host.Arch == "" {
		return Host{}, errors.New("libvirt capabilities report no host CPU architecture")
	}
	host.GuestArches = []string{}
	for _, g := range caps.Guests {
		if g.OSType != "hvm" || g.Arch.Name == "" {
			continue
		}
		host.GuestArches = append(host.GuestArches, g.Arch.Name)
		if g.Arch.Name != host.Arch {
			continue
		}
		for _, d := range g.Arch.Domains {
			if d.Type == "kvm" {
				host.KVM = true
			}
		}
	}
	return host, nil
}

// freePCIeRootPorts counts the domain's pcie-root-port controllers that no
// device (or other controller) sits on, or returns -1 when it has none.
func freePCIeRootPorts(domainXML string) (int, error) {
	ports := map[uint64]bool{}
	used := map[uint64]bool{}
	dec := xml.NewDecoder(strings.NewReader(domainXML))
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, fmt.Errorf("parsing domain XML: %w", err)
		}
		el, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		attrs := map[string]string{}
		for _, a := range el.Attr {
			attrs[a.Name.Local] = a.Value
		}
		switch {
		case el.Name.Local == "controller" && attrs["type"] == "pci" && attrs["model"] == "pcie-root-port":
			if idx, err := strconv.ParseUint(attrs["index"], 0, 32); err == nil {
				ports[idx] = true
			}
		case el.Name.Local == "address" && attrs["type"] == "pci":
			if bus, err := strconv.ParseUint(attrs["bus"], 0, 32); err == nil {
				used[bus] = true
			}
		}
	}
	if len(ports) == 0 {
		return -1, nil
	}
	free := 0
	for idx := range ports {
		if !used[idx] {
			free++
		}
	}
	return free, nil
}
