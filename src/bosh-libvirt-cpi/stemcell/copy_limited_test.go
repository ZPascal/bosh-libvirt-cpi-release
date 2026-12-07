package stemcell_test

import (
	"bytes"
	"strings"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	"bosh-libvirt-cpi/stemcell"
)

var _ = Describe("CopyLimited", func() {
	It("copies input up to the limit", func() {
		var out bytes.Buffer
		Expect(stemcell.CopyLimited(&out, strings.NewReader("12345"), 5)).To(Succeed())
		Expect(out.String()).To(Equal("12345"))
	})

	It("fails instead of truncating input over the limit", func() {
		var out bytes.Buffer
		err := stemcell.CopyLimited(&out, strings.NewReader("123456"), 5)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("exceeds"))
	})
})
