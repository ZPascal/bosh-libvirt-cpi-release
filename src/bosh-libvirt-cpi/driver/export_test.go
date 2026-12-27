package driver

// Test-only access to unexported helpers.
var (
	IsDeviceMissing   = isDeviceMissing
	DiskTargetFromXML = diskTargetFromXML
	DomainHasTarget   = domainHasTarget
	DomainDiskTargets = domainDiskTargets
	RemoveDomain      = removeDomain
	NormalizeLookup   = normalizeLookupErr
)

// FreePCIeRootPorts exposes freePCIeRootPorts to the external test package.
var FreePCIeRootPorts = freePCIeRootPorts
