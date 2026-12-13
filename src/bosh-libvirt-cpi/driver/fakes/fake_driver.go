package fakes

import "bosh-libvirt-cpi/driver"

type FakeDriver struct {
	DefineDomainXML string
	DefineDomainErr error

	StartDomainID  string
	StartDomainErr error

	ShutdownDomainID  string
	ShutdownDomainErr error

	DestroyDomainID  string
	DestroyDomainErr error

	RebootDomainID  string
	RebootDomainErr error

	LookupDomainID  string
	LookupDomainDom driver.Domain
	LookupDomainErr error

	UpdateMemoryID  string
	UpdateMemoryMB  int
	UpdateMemoryErr error

	UpdateCPUsID  string
	UpdateCPUs    int
	UpdateCPUsErr error

	CreateStorageVolPool   string
	CreateStorageVolName   string
	CreateStorageVolSizeMB int
	CreateStorageVolPath   string
	CreateStorageVolErr    error

	DeleteStorageVolPool string
	DeleteStorageVolName string
	DeleteStorageVolErr  error

	AttachDeviceCalls []DeviceCall
	AttachDeviceErr   error

	DetachDeviceCalls []DeviceCall
	DetachDeviceErr   error

	DiskTargetsID     string
	DiskTargetsResult []string
	DiskTargetsErr    error

	// HotplugSlotsResult is returned by HotplugSlots; nil means -1 (no
	// root-port limit).
	HotplugSlotsResult *int
	HotplugSlotsErr    error

	HostResult driver.Host // zero = an x86_64 KVM host
	HostErr    error
	HostCalls  int

	IsMissingDomainErrInput  error
	IsMissingDomainErrResult bool
}

// DeviceCall records one AttachDevice/DetachDevice invocation.
type DeviceCall struct {
	ID  string
	XML string
}

var _ driver.Driver = &FakeDriver{}

func (d *FakeDriver) AttachDevice(id, xml string) error {
	d.AttachDeviceCalls = append(d.AttachDeviceCalls, DeviceCall{ID: id, XML: xml})
	return d.AttachDeviceErr
}

func (d *FakeDriver) DetachDevice(id, xml string) error {
	d.DetachDeviceCalls = append(d.DetachDeviceCalls, DeviceCall{ID: id, XML: xml})
	return d.DetachDeviceErr
}

func (d *FakeDriver) HotplugSlots(id string) (int, error) {
	if d.HotplugSlotsResult == nil {
		return -1, d.HotplugSlotsErr
	}
	return *d.HotplugSlotsResult, d.HotplugSlotsErr
}

func (d *FakeDriver) DiskTargets(id string) ([]string, error) {
	d.DiskTargetsID = id
	return d.DiskTargetsResult, d.DiskTargetsErr
}

func (d *FakeDriver) DefineDomain(xml string) error {
	d.DefineDomainXML = xml
	return d.DefineDomainErr
}

func (d *FakeDriver) StartDomain(id string) error {
	d.StartDomainID = id
	return d.StartDomainErr
}

func (d *FakeDriver) ShutdownDomain(id string) error {
	d.ShutdownDomainID = id
	return d.ShutdownDomainErr
}

func (d *FakeDriver) DestroyDomain(id string) error {
	d.DestroyDomainID = id
	return d.DestroyDomainErr
}

func (d *FakeDriver) RebootDomain(id string) error {
	d.RebootDomainID = id
	return d.RebootDomainErr
}

func (d *FakeDriver) LookupDomain(id string) (driver.Domain, error) {
	d.LookupDomainID = id
	return d.LookupDomainDom, d.LookupDomainErr
}

func (d *FakeDriver) UpdateDomainMemory(id string, memoryMB int) error {
	d.UpdateMemoryID = id
	d.UpdateMemoryMB = memoryMB
	return d.UpdateMemoryErr
}

func (d *FakeDriver) UpdateDomainCPUs(id string, cpus int) error {
	d.UpdateCPUsID = id
	d.UpdateCPUs = cpus
	return d.UpdateCPUsErr
}

func (d *FakeDriver) CreateStorageVol(poolName, volName string, sizeMB int) (string, error) {
	d.CreateStorageVolPool = poolName
	d.CreateStorageVolName = volName
	d.CreateStorageVolSizeMB = sizeMB
	return d.CreateStorageVolPath, d.CreateStorageVolErr
}

func (d *FakeDriver) DeleteStorageVol(poolName, volName string) error {
	d.DeleteStorageVolPool = poolName
	d.DeleteStorageVolName = volName
	return d.DeleteStorageVolErr
}

func (d *FakeDriver) IsMissingDomainErr(err error) bool {
	d.IsMissingDomainErrInput = err
	return d.IsMissingDomainErrResult
}

func (d *FakeDriver) Host() (driver.Host, error) {
	d.HostCalls++
	return d.HostResult.Resolved(), d.HostErr
}
