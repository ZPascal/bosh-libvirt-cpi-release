package domains_test

import (
	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	"bosh-libvirt-cpi/driver/domains"
)

var _ = Describe("ForURI", func() {
	It("picks the domain builder for the libvirt URI", func() {
		Expect(domains.ForURI("qemu:///system")).To(Equal(domains.QEMUDomainBuilder{}))
		Expect(domains.ForURI("qemu+ssh://host/system")).To(Equal(domains.QEMUDomainBuilder{}))
		Expect(domains.ForURI("qemu:///system?kernel=1")).To(Equal(domains.QEMUKernelDomainBuilder{}))
		Expect(domains.ForURI("lxc:///")).To(Equal(domains.LXCDomainBuilder{}))
		Expect(domains.ForURI("vbox:///session")).To(Equal(domains.VBoxDomainBuilder{}))
		Expect(domains.ForURI("")).To(Equal(domains.QEMUDomainBuilder{}))
	})
})
