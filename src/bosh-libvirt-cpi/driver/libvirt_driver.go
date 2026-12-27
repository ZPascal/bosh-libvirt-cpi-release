package driver

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"time"

	boshlog "github.com/cloudfoundry/bosh-utils/logger"
	libvirt "libvirt.org/go/libvirt"
)

// LibvirtDriver implements Driver against a real libvirt connection.
type LibvirtDriver struct {
	conn       LibvirtConn
	domBuilder DomainBuilder
	logTag     string
	logger     boshlog.Logger

	reconnectDelay    time.Duration
	reconnectAttempts int
}

// NewLibvirtDriver returns a LibvirtDriver using conn and builder.
func NewLibvirtDriver(conn LibvirtConn, builder DomainBuilder, logger boshlog.Logger) LibvirtDriver {
	return LibvirtDriver{
		conn:       conn,
		domBuilder: builder,
		logTag:     "driver.LibvirtDriver",
		logger:     logger,

		reconnectDelay:    time.Second,
		reconnectAttempts: 3,
	}
}

// WithReconnectDelay sets the base delay between reconnect attempts
// (the n-th attempt waits n*delay). Mainly useful to speed up tests.
func (d LibvirtDriver) WithReconnectDelay(delay time.Duration) LibvirtDriver {
	d.reconnectDelay = delay
	return d
}

func (d LibvirtDriver) withDomain(id string, fn func(*libvirt.Domain) error) error {
	dom, err := d.conn.LookupDomainByName(id)
	if err != nil {
		return err
	}
	if dom == nil {
		return fmt.Errorf("domain '%s' not found", id)
	}
	defer dom.Free() //nolint // releases C-level reference per libvirt Go binding docs
	return fn(dom)
}

func (d LibvirtDriver) DefineDomain(xml string) error {
	d.logger.Debug(d.logTag, "Defining domain")
	_, err := d.conn.DomainDefineXML(xml)
	return err
}

func (d LibvirtDriver) StartDomain(id string) error {
	d.logger.Debug(d.logTag, "Starting domain '%s'", id)
	return d.withDomain(id, func(dom *libvirt.Domain) error { return dom.Create() })
}

func (d LibvirtDriver) ShutdownDomain(id string) error {
	d.logger.Debug(d.logTag, "Shutting down domain '%s'", id)
	return d.withReconnect("shutdown of '"+id+"'", func() error {
		return d.withDomain(id, func(dom *libvirt.Domain) error {
			// A retried Shutdown can reach a domain the lost call already
			// stopped; "domain is not running" means the job is done.
			if err := dom.Shutdown(); err != nil && !isNotRunning(err) {
				return err
			}
			return nil
		})
	})
}

// isNotRunning reports whether err is libvirt's "domain is not running".
func isNotRunning(err error) bool {
	var lverr libvirt.Error
	return errors.As(err, &lverr) && lverr.Code == libvirt.ERR_OPERATION_INVALID
}

// isConnectionLost reports whether err means the RPC connection to libvirtd
// was dropped, e.g. "End of file while reading data: Input/output error" or
// "internal error: client socket is closed".
func isConnectionLost(err error) bool {
	var lverr libvirt.Error
	if !errors.As(err, &lverr) {
		return false
	}
	if lverr.Code == libvirt.ERR_INVALID_CONN {
		return true
	}
	if lverr.Domain != libvirt.FROM_RPC {
		return false
	}
	switch lverr.Code {
	case libvirt.ERR_SYSTEM_ERROR, libvirt.ERR_RPC, libvirt.ERR_INTERNAL_ERROR:
		return true
	}
	return false
}

// withReconnect runs op and, if libvirtd dropped the connection, reconnects
// and runs it again. Only use it for idempotent operations.
func (d LibvirtDriver) withReconnect(what string, op func() error) error {
	err := op()
	var rerr error
	for attempt := 1; attempt <= d.reconnectAttempts && err != nil && isConnectionLost(err); attempt++ {
		d.logger.Warn(d.logTag, "Connection lost during %s, reconnecting (attempt %d): %s", what, attempt, err)
		time.Sleep(time.Duration(attempt) * d.reconnectDelay)
		if rerr = d.conn.Reconnect(); rerr != nil {
			d.logger.Warn(d.logTag, "Reconnect failed: %s", rerr)
			if errors.Is(rerr, ErrNoReconnectURI) {
				break
			}
			continue
		}
		err = op()
	}
	if err != nil && rerr != nil {
		return fmt.Errorf("%w (reconnect failed: %s)", err, rerr)
	}
	return err
}

// DestroyDomain stops and undefines the domain. It is idempotent, so it
// survives libvirtd dropping the connection mid-call (seen with the LXC driver).
func (d LibvirtDriver) DestroyDomain(id string) error {
	err := d.withReconnect("destroy of '"+id+"'", func() error { return d.destroyDomain(id) })
	if err != nil && errors.Is(err, libvirt.ERR_NO_DOMAIN) {
		return nil
	}
	return err
}

func (d LibvirtDriver) destroyDomain(id string) error {
	d.logger.Debug(d.logTag, "Destroying domain '%s'", id)
	return d.withDomain(id, func(dom *libvirt.Domain) error { return removeDomain(dom, lockedRetryDelay) })
}

// removableDomain is the part of *libvirt.Domain that removeDomain needs.
type removableDomain interface {
	Destroy() error
	IsActive() (bool, error)
	Undefine() error
}

const (
	lockedRetryDelay = 500 * time.Millisecond
	lockedAttempts   = 20
)

// removeDomain stops dom if necessary and undefines it. VirtualBox fails to
// destroy a machine that is already off, and keeps one locked for a moment
// after powering it off.
func removeDomain(dom removableDomain, retryDelay time.Duration) error {
	if err := dom.Destroy(); err != nil {
		if !errors.Is(err, libvirt.ERR_NO_DOMAIN) && !isNotRunning(err) {
			if active, activeErr := dom.IsActive(); activeErr != nil || active {
				return err
			}
		}
	}
	err := dom.Undefine()
	for attempt := 1; attempt < lockedAttempts && isLocked(err); attempt++ {
		time.Sleep(retryDelay)
		err = dom.Undefine()
	}
	return err
}

// isLocked reports whether err is VirtualBox refusing to touch a locked machine.
func isLocked(err error) bool {
	return err != nil && strings.Contains(err.Error(), "while it is locked")
}

func (d LibvirtDriver) RebootDomain(id string) error {
	d.logger.Debug(d.logTag, "Rebooting domain '%s'", id)
	return d.withDomain(id, func(dom *libvirt.Domain) error { return dom.Reboot(libvirt.DOMAIN_REBOOT_DEFAULT) })
}

func (d LibvirtDriver) LookupDomain(id string) (Domain, error) {
	d.logger.Debug(d.logTag, "Looking up domain '%s'", id)
	var dom *libvirt.Domain
	err := d.withReconnect("lookup of '"+id+"'", func() error {
		var lerr error
		dom, lerr = d.conn.LookupDomainByName(id)
		return lerr
	})
	if err != nil {
		return nil, err
	}
	return &LibvirtDomainWrapper{dom}, nil
}

func (d LibvirtDriver) UpdateDomainMemory(id string, memoryMB int) error {
	d.logger.Debug(d.logTag, "Updating memory for domain '%s' to %dMB", id, memoryMB)
	return d.withDomain(id, func(dom *libvirt.Domain) error {
		kib := uint64(memoryMB) * 1024
		// Set max first: libvirt enforces current <= max, so raising max before current allows scale-up.
		if err := dom.SetMemoryFlags(kib, libvirt.DOMAIN_MEM_CONFIG|libvirt.DOMAIN_MEM_MAXIMUM); err != nil {
			return err
		}
		return dom.SetMemoryFlags(kib, libvirt.DOMAIN_MEM_CONFIG)
	})
}

func (d LibvirtDriver) UpdateDomainCPUs(id string, cpus int) error {
	d.logger.Debug(d.logTag, "Updating CPUs for domain '%s' to %d", id, cpus)
	return d.withDomain(id, func(dom *libvirt.Domain) error {
		// Set max first: libvirt enforces current <= max, so raising max before current allows scale-up.
		if err := dom.SetVcpusFlags(uint(cpus), libvirt.DOMAIN_VCPU_CONFIG|libvirt.DOMAIN_VCPU_MAXIMUM); err != nil {
			return err
		}
		return dom.SetVcpusFlags(uint(cpus), libvirt.DOMAIN_VCPU_CONFIG)
	})
}

// deviceModifyFlags always updates the persistent config and, for a running
// domain, the live one too, so a hot-plugged disk survives a restart.
func deviceModifyFlags(dom *libvirt.Domain) (libvirt.DomainDeviceModifyFlags, error) {
	flags := libvirt.DOMAIN_DEVICE_MODIFY_CONFIG
	active, err := dom.IsActive()
	if err != nil {
		return 0, err
	}
	if active {
		flags |= libvirt.DOMAIN_DEVICE_MODIFY_LIVE
	}
	return flags, nil
}

func (d LibvirtDriver) AttachDevice(id, xml string) error {
	d.logger.Debug(d.logTag, "Attaching device to domain '%s'", id)
	return d.withDomain(id, func(dom *libvirt.Domain) error {
		flags, err := deviceModifyFlags(dom)
		if err != nil {
			return err
		}
		return dom.AttachDeviceFlags(xml, flags)
	})
}

// detachWaitTimeout bounds how long DetachDevice waits for the guest to
// release a live device; libvirt returns before the guest has acknowledged.
const detachWaitTimeout = 30 * time.Second

// errDetachPending means the guest hasn't released a live device in time.
var errDetachPending = errors.New("guest has not released the disk yet")

func (d LibvirtDriver) DetachDevice(id, xml string) error {
	d.logger.Debug(d.logTag, "Detaching device from domain '%s'", id)
	return d.withDomain(id, func(dom *libvirt.Domain) error {
		flags, err := deviceModifyFlags(dom)
		if err != nil {
			return err
		}
		if err := dom.DetachDeviceFlags(xml, flags); err != nil {
			if isDeviceMissing(err) {
				d.logger.Debug(d.logTag, "Device already detached from domain '%s'", id)
				return nil
			}
			return err
		}
		if flags&libvirt.DOMAIN_DEVICE_MODIFY_LIVE == 0 {
			return nil
		}
		err = d.waitForDiskRemoval(dom, diskTargetFromXML(xml))
		if errors.Is(err, errDetachPending) {
			// The device is already gone from the domain's config; only the live
			// unplug waits for the guest. A hung or not-yet-booted guest never
			// acknowledges it, and failing here would block BOSH from detaching
			// (and then recreating) an unresponsive VM. QEMU releases the image
			// when the guest acks or the domain is destroyed.
			d.logger.Warn(d.logTag, "Domain '%s': %s; continuing", id, err)
			return nil
		}
		return err
	})
}

// DiskTargets returns the target devs of the domain's disks, from the live
// domain while it runs: a disk the guest hasn't released yet is still there.
func (d LibvirtDriver) DiskTargets(id string) ([]string, error) {
	var targets []string
	err := d.withDomain(id, func(dom *libvirt.Domain) error {
		domXML, err := dom.GetXMLDesc(0)
		if err != nil {
			return err
		}
		targets, err = domainDiskTargets(domXML)
		return err
	})
	return targets, err
}

// HotplugSlots returns how many more devices the live domain can hot-plug
// into a free PCIe root port, or -1 when it has no root ports (an x86_64 "pc"
// machine hot-plugs into its conventional PCI bus without that limit).
func (d LibvirtDriver) HotplugSlots(id string) (int, error) {
	slots := -1
	err := d.withDomain(id, func(dom *libvirt.Domain) error {
		domXML, err := dom.GetXMLDesc(0)
		if err != nil {
			return err
		}
		slots, err = freePCIeRootPorts(domXML)
		return err
	})
	return slots, err
}

// waitForDiskRemoval polls the live domain until the guest has released the
// disk at target, so the image can be attached elsewhere right away (QEMU
// holds a write lock on it until then).
func (d LibvirtDriver) waitForDiskRemoval(dom *libvirt.Domain, target string) error {
	if target == "" {
		return nil
	}
	deadline := time.Now().Add(detachWaitTimeout)
	for {
		liveXML, err := dom.GetXMLDesc(0)
		if err != nil {
			return err
		}
		if !domainHasTarget(liveXML, target) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: disk %s still attached after %s", errDetachPending, target, detachWaitTimeout)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func (d LibvirtDriver) CreateStorageVol(poolName, volName string, sizeMB int) (string, error) {
	d.logger.Debug(d.logTag, "Creating storage vol '%s' in pool '%s'", volName, poolName)
	pool, err := d.conn.LookupStoragePoolByName(poolName)
	if err != nil {
		return "", err
	}
	defer pool.Free() //nolint
	sizeBytes := uint64(sizeMB) * 1024 * 1024
	xml := fmt.Sprintf(`<volume><name>%s</name><capacity unit="bytes">%d</capacity></volume>`, xmlEscape(volName), sizeBytes)
	vol, err := pool.StorageVolCreateXML(xml, 0)
	if err != nil {
		return "", err
	}
	defer vol.Free() //nolint
	path, err := vol.GetPath()
	if err != nil {
		return "", err
	}
	return path, nil
}

func (d LibvirtDriver) DeleteStorageVol(poolName, volName string) error {
	d.logger.Debug(d.logTag, "Deleting storage vol '%s' from pool '%s'", volName, poolName)
	pool, err := d.conn.LookupStoragePoolByName(poolName)
	if err != nil {
		if errors.Is(err, libvirt.ERR_NO_STORAGE_POOL) {
			return nil
		}
		return err
	}
	defer pool.Free() //nolint
	vol, err := pool.LookupStorageVolByName(volName)
	if err != nil {
		if errors.Is(err, libvirt.ERR_NO_STORAGE_VOL) {
			return nil
		}
		return err
	}
	defer vol.Free() //nolint
	return vol.Delete(libvirt.STORAGE_VOL_DELETE_NORMAL)
}

func (d LibvirtDriver) Host() (Host, error) {
	var capsXML string
	var version uint32
	err := d.withReconnect("capabilities lookup", func() error {
		var err error
		if capsXML, err = d.conn.GetCapabilities(); err != nil {
			return err
		}
		version, err = d.conn.GetLibVersion()
		return err
	})
	if err != nil {
		return Host{}, err
	}
	host, err := hostFromCapabilities(capsXML)
	host.LibvirtVersion = version
	return host, err
}

func (d LibvirtDriver) IsMissingDomainErr(err error) bool {
	return errors.Is(err, libvirt.ERR_NO_DOMAIN)
}

// LibvirtDomainWrapper wraps *libvirt.Domain to implement the Domain interface.
type LibvirtDomainWrapper struct {
	dom *libvirt.Domain
}

func (w *LibvirtDomainWrapper) GetName() (string, error) {
	return w.dom.GetName()
}

func (w *LibvirtDomainWrapper) GetState() (int, int, error) {
	state, reason, err := w.dom.GetState()
	return int(state), reason, err
}

func (w *LibvirtDomainWrapper) IsActive() (bool, error) {
	active, err := w.dom.IsActive()
	return active, err
}

func (w *LibvirtDomainWrapper) Free() error { return w.dom.Free() }

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
