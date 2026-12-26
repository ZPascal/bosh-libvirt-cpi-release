package driver_test

import (
	"errors"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	libvirt "libvirt.org/go/libvirt"

	"bosh-libvirt-cpi/driver"
)

var _ = Describe("lookup errors", func() {
	// What looking up a missing domain returns from the VirtualBox driver.
	unknown := libvirt.Error{Code: libvirt.ERR_INTERNAL_ERROR, Domain: libvirt.FROM_NONE, Message: "An error occurred, but the cause is unknown"}
	listing := func(names ...string) func() ([]string, error) {
		return func() ([]string, error) { return names, nil }
	}

	It("reports a missing domain when an unexplained failure is for an unlisted name", func() {
		err := driver.NormalizeLookup("vm-1", unknown, listing("vm-2"))
		Expect(errors.Is(err, libvirt.ERR_NO_DOMAIN)).To(BeTrue())
	})

	It("keeps the error when the domain is listed", func() {
		Expect(driver.NormalizeLookup("vm-1", unknown, listing("vm-1"))).To(Equal(error(unknown)))
	})

	It("keeps the error when domains cannot be listed", func() {
		failing := func() ([]string, error) { return nil, errors.New("list failed") }
		Expect(driver.NormalizeLookup("vm-1", unknown, failing)).To(Equal(error(unknown)))
	})

	It("keeps errors that have a known cause", func() {
		rpcErr := libvirt.Error{Code: libvirt.ERR_INTERNAL_ERROR, Domain: libvirt.FROM_RPC}
		Expect(driver.NormalizeLookup("vm-1", rpcErr, listing())).To(Equal(error(rpcErr)))
	})
})
