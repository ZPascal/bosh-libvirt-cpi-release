package driver_test

import (
	"errors"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	libvirt "libvirt.org/go/libvirt"

	"bosh-libvirt-cpi/driver"
)

type fakeRemovableDomain struct {
	destroyErr    error
	active        bool
	undefineErrs  []error // returned by successive Undefine calls, then nil
	undefineCalls int
}

func (f *fakeRemovableDomain) Destroy() error          { return f.destroyErr }
func (f *fakeRemovableDomain) IsActive() (bool, error) { return f.active, nil }

func (f *fakeRemovableDomain) Undefine() error {
	f.undefineCalls++
	if f.undefineCalls <= len(f.undefineErrs) {
		return f.undefineErrs[f.undefineCalls-1]
	}
	return nil
}

var _ = Describe("removing a domain", func() {
	// What the VirtualBox driver returns, as seen with libvirt 12.10.0.
	poweredDown := libvirt.Error{Code: libvirt.ERR_OPERATION_FAILED, Message: "operation failed: machine already powered down"}
	locked := libvirt.Error{Code: libvirt.ERR_INTERNAL_ERROR, Message: "internal error: could not delete the domain: MachineWrap: Cannot unregister the machine 'vm-1' while it is locked"}

	It("undefines an inactive domain even though destroy fails", func() {
		dom := &fakeRemovableDomain{destroyErr: poweredDown}
		Expect(driver.RemoveDomain(dom, 0)).To(Succeed())
		Expect(dom.undefineCalls).To(Equal(1))
	})

	It("keeps a domain that is still active when destroy fails", func() {
		dom := &fakeRemovableDomain{destroyErr: errors.New("destroy failed"), active: true}
		Expect(driver.RemoveDomain(dom, 0)).To(MatchError("destroy failed"))
		Expect(dom.undefineCalls).To(Equal(0))
	})

	It("retries undefine while the machine is still locked", func() {
		dom := &fakeRemovableDomain{undefineErrs: []error{locked, locked}}
		Expect(driver.RemoveDomain(dom, 0)).To(Succeed())
		Expect(dom.undefineCalls).To(Equal(3))
	})

	It("gives up when the lock is never released", func() {
		errs := make([]error, 100)
		for i := range errs {
			errs[i] = locked
		}
		dom := &fakeRemovableDomain{undefineErrs: errs}
		Expect(driver.RemoveDomain(dom, 0)).To(MatchError(ContainSubstring("locked")))
		Expect(dom.undefineCalls).To(Equal(20))
	})

	It("does not retry other undefine errors", func() {
		dom := &fakeRemovableDomain{undefineErrs: []error{errors.New("boom")}}
		Expect(driver.RemoveDomain(dom, 0)).To(MatchError("boom"))
		Expect(dom.undefineCalls).To(Equal(1))
	})
})
