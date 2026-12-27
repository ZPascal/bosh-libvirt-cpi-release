package domains

import (
	"net/url"

	"bosh-libvirt-cpi/driver"
)

// ForURI returns the domain builder for a libvirt URI: VirtualBox for vbox://,
// LXC for lxc://, and QEMU otherwise, with direct kernel boot of an ext4
// rootfs when the URI carries ?kernel=1.
func ForURI(uri string) driver.DomainBuilder {
	u, err := url.Parse(uri)
	if err != nil {
		return QEMUDomainBuilder{}
	}
	switch u.Scheme {
	case "vbox":
		return VBoxDomainBuilder{}
	case "lxc":
		return LXCDomainBuilder{}
	default:
		if u.Query().Get("kernel") != "" {
			return QEMUKernelDomainBuilder{}
		}
		return QEMUDomainBuilder{}
	}
}
