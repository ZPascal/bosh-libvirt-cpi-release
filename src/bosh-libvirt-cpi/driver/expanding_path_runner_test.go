package driver_test

import (
	"errors"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	. "bosh-libvirt-cpi/driver"
	"bosh-libvirt-cpi/driver/fakes"
)

// homeRunner is a RawRunner whose home directory lookups are counted.
type homeRunner struct {
	fakes.FakeRunner
	home    string
	homeErr error
	lookups int
}

func (r *homeRunner) HomeDir() (string, error) {
	r.lookups++
	return r.home, r.homeErr
}

var _ = Describe("ExpandingPathRunner", func() {
	Describe("ExpandPath", func() {
		It("resolves a leading ~ to the runner's home directory once", func() {
			raw := &homeRunner{home: "/root"}
			runner := NewExpandingPathRunner(raw)

			Expect(runner.ExpandPath("~/.bosh_libvirt_cpi")).To(Equal("/root/.bosh_libvirt_cpi"))
			Expect(runner.ExpandPath("~")).To(Equal("/root"))
			Expect(raw.lookups).To(Equal(1))
		})

		It("leaves absolute paths alone without looking up the home directory", func() {
			raw := &homeRunner{homeErr: errors.New("no SSH")}
			runner := NewExpandingPathRunner(raw)

			Expect(runner.ExpandPath("/tmp/bosh_libvirt_cpi")).To(Equal("/tmp/bosh_libvirt_cpi"))
			Expect(raw.lookups).To(Equal(0))
		})

		It("fails when the home directory can't be looked up", func() {
			runner := NewExpandingPathRunner(&homeRunner{homeErr: errors.New("no SSH")})

			_, err := runner.ExpandPath("~/x")
			Expect(err).To(MatchError("no SSH"))
		})
	})
})
