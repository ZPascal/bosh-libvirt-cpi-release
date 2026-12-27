package driver

import (
	"errors"
	"slices"

	libvirt "libvirt.org/go/libvirt"
)

// LibvirtConn wraps *libvirt.Connect to make LibvirtDriver unit-testable.
type LibvirtConn interface {
	DomainDefineXML(xml string) (*libvirt.Domain, error)
	LookupDomainByName(id string) (*libvirt.Domain, error)
	LookupStoragePoolByName(name string) (*libvirt.StoragePool, error)
	GetCapabilities() (string, error)
	GetLibVersion() (uint32, error)
	Close() (int, error)
	// Reconnect re-opens the connection after libvirtd dropped it.
	Reconnect() error
}

// LibvirtConnImpl wraps a real *libvirt.Connect.
type LibvirtConnImpl struct {
	conn *libvirt.Connect
	uri  string
}

// NewLibvirtConnImpl wraps a real *libvirt.Connect in a LibvirtConnImpl.
func NewLibvirtConnImpl(conn *libvirt.Connect) *LibvirtConnImpl {
	return &LibvirtConnImpl{conn: conn}
}

// NewReconnectableLibvirtConn wraps conn and remembers uri so that Reconnect
// can re-establish the connection after libvirtd drops it.
func NewReconnectableLibvirtConn(conn *libvirt.Connect, uri string) *LibvirtConnImpl {
	return &LibvirtConnImpl{conn: conn, uri: uri}
}

// ErrNoReconnectURI is returned by Reconnect when the connection was created
// without a URI (NewLibvirtConnImpl) and so cannot be re-opened.
var ErrNoReconnectURI = errors.New("cannot reconnect: no URI recorded")

// Reconnect opens a fresh connection to the original URI.
func (c *LibvirtConnImpl) Reconnect() error {
	if c.uri == "" {
		return ErrNoReconnectURI
	}
	conn, err := libvirt.NewConnect(c.uri)
	if err != nil {
		return err
	}
	if c.conn != nil {
		_, _ = c.conn.Close()
	}
	c.conn = conn
	return nil
}

func (c *LibvirtConnImpl) DomainDefineXML(xml string) (*libvirt.Domain, error) {
	return c.conn.DomainDefineXML(xml)
}
func (c *LibvirtConnImpl) LookupDomainByName(id string) (*libvirt.Domain, error) {
	dom, err := c.conn.LookupDomainByName(id)
	if err != nil {
		return nil, normalizeLookupErr(id, err, c.domainNames)
	}
	return dom, nil
}

func (c *LibvirtConnImpl) domainNames() ([]string, error) {
	domains, err := c.conn.ListAllDomains(0)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(domains))
	for i := range domains {
		name, err := domains[i].GetName()
		_ = domains[i].Free()
		if err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, nil
}
func (c *LibvirtConnImpl) LookupStoragePoolByName(name string) (*libvirt.StoragePool, error) {
	return c.conn.LookupStoragePoolByName(name)
}
func (c *LibvirtConnImpl) GetCapabilities() (string, error) {
	return c.conn.GetCapabilities()
}

func (c *LibvirtConnImpl) Close() (int, error) {
	return c.conn.Close()
}

// normalizeLookupErr turns a lookup failure that has no reported cause into
// ERR_NO_DOMAIN, provided names shows the domain is absent. The VirtualBox
// driver fails lookups of missing domains this way, which would otherwise make
// deleting an already deleted VM fail.
func normalizeLookupErr(id string, err error, names func() ([]string, error)) error {
	var lverr libvirt.Error
	if !errors.As(err, &lverr) || lverr.Code != libvirt.ERR_INTERNAL_ERROR || lverr.Domain != libvirt.FROM_NONE {
		return err
	}
	listed, listErr := names()
	if listErr != nil || slices.Contains(listed, id) {
		return err
	}
	return libvirt.Error{Code: libvirt.ERR_NO_DOMAIN, Domain: libvirt.FROM_DOM, Message: "domain '" + id + "' not found"}
}

func (c *LibvirtConnImpl) GetLibVersion() (uint32, error) {
	return c.conn.GetLibVersion()
}
