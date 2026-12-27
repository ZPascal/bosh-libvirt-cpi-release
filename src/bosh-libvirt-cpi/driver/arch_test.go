package driver_test

import (
	"errors"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	"bosh-libvirt-cpi/driver"
	"bosh-libvirt-cpi/driver/fakes"
)

var _ = Describe("guest architectures", func() {
	It("normalizes architecture names", func() {
		for in, want := range map[string]string{
			"arm64": "aarch64", "ARM64": "aarch64", "aarch64": "aarch64",
			"x86_64": "x86_64", "amd64": "x86_64", " x86_64\n": "x86_64", "": "",
		} {
			Expect(driver.NormalizeArch(in)).To(Equal(want), "input %q", in)
		}
	})

	It("rejects architectures the CPI can't run instead of guessing", func() {
		for _, in := range []string{"ppc64le", "s390x", "riscv64", "armv8", "x86"} {
			_, err := driver.NormalizeArch(in)
			Expect(err).To(MatchError(ContainSubstring("unsupported stemcell architecture")), in)
		}
	})

	It("runs a stemcell that doesn't say on the host's architecture", func() {
		Expect(driver.GuestArch("", driver.Host{Arch: "aarch64"})).To(Equal("aarch64"))
		Expect(driver.GuestArch("", driver.Host{})).To(Equal("x86_64"))
		Expect(driver.GuestArch("x86_64", driver.Host{Arch: "aarch64"})).To(Equal("x86_64"))
	})

	It("uses KVM only for the host's architecture on a host that offers it", func() {
		Expect(driver.AccelerationFor("aarch64", driver.Host{Arch: "aarch64", KVM: true})).To(Equal("kvm"))
		Expect(driver.AccelerationFor("", driver.Host{Arch: "aarch64", KVM: true})).To(Equal("kvm"))
		Expect(driver.AccelerationFor("aarch64", driver.Host{Arch: "aarch64"})).To(Equal("qemu"))
		Expect(driver.AccelerationFor("x86_64", driver.Host{Arch: "aarch64", KVM: true})).To(Equal("qemu"))
		Expect(driver.AccelerationFor("x86_64", driver.Host{})).To(Equal("kvm"), "an unknown host is an x86_64 KVM host")
	})

	It("explains an assumed architecture when the backend can't run it", func() {
		b := &fakes.FakeDomainBuilder{CheckGuestArchErr: errors.New("aarch64 stemcells need the QEMU kernel-boot backend")}
		host := driver.Host{Arch: "aarch64", KVM: true}

		_, err := driver.CheckGuestArch(b, "", host)
		Expect(err).To(MatchError(ContainSubstring("doesn't declare its architecture, so the libvirt host's aarch64 was assumed")))
		Expect(err).To(MatchError(ContainSubstring("kernel-boot backend")))

		_, err = driver.CheckGuestArch(b, "aarch64", host)
		Expect(err).To(MatchError("aarch64 stemcells need the QEMU kernel-boot backend"), "a declared architecture isn't explained")

		b.CheckGuestArchErr = nil
		Expect(driver.CheckGuestArch(b, "", host)).To(Equal("aarch64"))
		Expect(b.CheckGuestArchCalls).To(Equal([]string{"aarch64", "aarch64", "aarch64"}))
	})

	It("tells when a native guest is emulated for lack of KVM", func() {
		Expect(driver.EmulatesNative("x86_64", driver.Host{Arch: "x86_64"})).To(BeTrue())
		Expect(driver.EmulatesNative("x86_64", driver.Host{Arch: "x86_64", KVM: true})).To(BeFalse())
		Expect(driver.EmulatesNative("aarch64", driver.Host{Arch: "x86_64"})).To(BeFalse(), "a foreign architecture is emulated by choice")
	})
})
