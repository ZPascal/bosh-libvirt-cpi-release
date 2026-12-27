// Package integrationtest holds the helpers the libvirt integration specs of
// the driver, stemcell and vm packages share. Only tests import it.
package integrationtest

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo" //nolint:revive,staticcheck // Ginkgo DSL
	. "github.com/onsi/gomega" //nolint:revive,staticcheck // Gomega DSL

	"bosh-libvirt-cpi/driver"
	"bosh-libvirt-cpi/driver/domains"
)

// Backend is the LIBVIRT_URI scheme the specs run against: "lxc", "vbox" or
// "qemu" (also when LIBVIRT_URI is unset or unparsable).
func Backend() string {
	u, err := url.Parse(os.Getenv("LIBVIRT_URI"))
	if err != nil {
		return "qemu"
	}
	switch u.Scheme {
	case "lxc", "vbox":
		return u.Scheme
	default:
		return "qemu"
	}
}

// DomBuilderFromEnv is the domain builder the CPI uses for LIBVIRT_URI
// (domains.ForURI), so qemu:///system?kernel=1 runs the kernel-boot backend.
func DomBuilderFromEnv() driver.DomainBuilder {
	return domains.ForURI(os.Getenv("LIBVIRT_URI"))
}

// SkipUnlessLibvirtRequired skips a libvirt integration spec whose libvirt
// isn't configured or reachable, but fails it when REQUIRE_LIBVIRT is set
// (CI), so a dropped LIBVIRT_URI can't make the suite pass without testing.
func SkipUnlessLibvirtRequired(reason string) {
	if os.Getenv("REQUIRE_LIBVIRT") != "" {
		Fail(reason+" (REQUIRE_LIBVIRT is set)", 1)
	}
	Skip(reason, 1)
}

// SkipUnlessStemcellRequired skips a spec that needs STEMCELL_PATH, but fails
// it when REQUIRE_STEMCELL is set (CI), so it can't pass without running.
func SkipUnlessStemcellRequired(reason string) {
	if os.Getenv("REQUIRE_STEMCELL") != "" {
		Fail(reason+" (REQUIRE_STEMCELL is set)", 1)
	}
	Skip(reason, 1)
}

// StemcellForImport returns what the director would hand the CPI's
// create_stemcell for STEMCELL_PATH: the stemcell tarball's `image` member
// (for warden-tar stemcells, the rootfs tarball), extracted into dir. Each spec
// gets its own copy because importing moves (renames) it into the store.
func StemcellForImport(dir string) string {
	in, err := os.Open(os.Getenv("STEMCELL_PATH"))
	ExpectWithOffset(1, err).ToNot(HaveOccurred())
	defer in.Close() //nolint:errcheck
	gz, err := gzip.NewReader(in)
	ExpectWithOffset(1, err).ToNot(HaveOccurred())
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		ExpectWithOffset(1, err).ToNot(HaveOccurred(), "no image in STEMCELL_PATH")
		if strings.TrimPrefix(hdr.Name, "./") != "image" {
			continue
		}
		dst := filepath.Join(dir, "stemcell-image.tgz")
		out, err := os.Create(dst) // #nosec G304 -- test-owned temp dir
		ExpectWithOffset(1, err).ToNot(HaveOccurred())
		defer out.Close()         //nolint:errcheck
		_, err = io.Copy(out, tr) // #nosec G110 -- trusted test input
		ExpectWithOffset(1, err).ToNot(HaveOccurred())
		return dst
	}
}

// StemcellArchFromEnv is the architecture to import STEMCELL_PATH with:
// STEMCELL_ARCH (x86_64, aarch64 or arm64), or "" (the host's) when unset.
func StemcellArchFromEnv() string {
	arch, err := driver.NormalizeArch(os.Getenv("STEMCELL_ARCH"))
	ExpectWithOffset(1, err).ToNot(HaveOccurred(), "STEMCELL_ARCH")
	return arch
}

// ExpectedGuestArch is the architecture a stemcell imported with
// StemcellArchFromEnv() records on d's libvirt host.
func ExpectedGuestArch(d driver.Driver) string {
	host, err := d.Host()
	ExpectWithOffset(1, err).ToNot(HaveOccurred())
	return driver.GuestArch(StemcellArchFromEnv(), host)
}
