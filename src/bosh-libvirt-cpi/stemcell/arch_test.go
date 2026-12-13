package stemcell_test

import (
	"errors"
	"strings"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"
	boshsys "github.com/cloudfoundry/bosh-utils/system"

	"bosh-libvirt-cpi/driver"
	driverfakes "bosh-libvirt-cpi/driver/fakes"
	"bosh-libvirt-cpi/stemcell"
	stemcellfakes "bosh-libvirt-cpi/stemcell/fakes"
)

var _ = Describe("stemcell architecture", func() {
	Describe("import and lookup", func() {
		var (
			runner  *driverfakes.FakeRunner
			drv     *driverfakes.FakeDriver
			builder *driverfakes.FakeDomainBuilder
			factory stemcell.Factory
			fakeFS  *stemcellfakes.FakeFS
		)

		BeforeEach(func() {
			logger := boshlog.NewLogger(boshlog.LevelNone)
			fakeFS = stemcellfakes.NewFakeFS(boshsys.NewOsFileSystem(logger))
			runner = &driverfakes.FakeRunner{}
			builder = &driverfakes.FakeDomainBuilder{DiskImageFormatResult: "qcow2", BuildStemcellDomainXML: "<domain/>"}
			drv = &driverfakes.FakeDriver{HostResult: driver.Host{Arch: "aarch64", KVM: true}}
			factory = stemcell.NewFactory(
				stemcell.FactoryOpts{DirPath: "/store/stemcells"},
				drv,
				builder,
				runner, fakeFS,
				&stemcellfakes.FakeUUIDGen{GeneratedUUID: "uuid-1"},
				&stemcellfakes.FakeCompressor{},
				logger,
			)
			factory.ConvertToQCOW2 = func(src, dst string) error { return nil }
			factory.DecompressImage = func(src, dst string) error { return nil }
		})

		AfterEach(func() { fakeFS.Cleanup() })

		It("records the architecture next to the image and reads it back", func() {
			sc, err := factory.ImportFromPath("/tmp/stemcell.tgz", "aarch64")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(runner.PutContents["/store/stemcells/sc-uuid-1/architecture"])).To(Equal("aarch64"))
			Expect(sc.Architecture()).To(Equal("aarch64"))
			Expect(builder.CheckGuestArchCalls).To(Equal([]string{"aarch64"}))
			Expect(builder.BuildStemcellDomainArch).To(Equal("aarch64"))
			Expect(builder.BuildStemcellDomainHost).To(Equal(driver.Host{Arch: "aarch64", KVM: true}), "placeholder domain for the stemcell's architecture on the host")

			found, err := factory.Find(apiv1.NewStemcellCID("sc-uuid-1"))
			Expect(err).ToNot(HaveOccurred())
			Expect(found.Architecture()).To(Equal("aarch64"))
		})

		It("creates the stemcell dir through the runner before recording the architecture (SSH hosts)", func() {
			var commands []string
			runner.ExecuteFunc = func(name string, args ...string) (string, int, error) {
				commands = append(commands, name+" "+strings.Join(args, " "))
				return "", 0, nil
			}
			_, err := factory.ImportFromPath("/tmp/stemcell.tgz", "aarch64")
			Expect(err).ToNot(HaveOccurred())
			Expect(commands).To(ContainElement("mkdir -p /store/stemcells/sc-uuid-1"))
		})

		It("records the host's architecture for a stemcell that doesn't say", func() {
			sc, err := factory.ImportFromPath("/tmp/stemcell.tgz", "")
			Expect(err).ToNot(HaveOccurred())
			Expect(string(runner.PutContents["/store/stemcells/sc-uuid-1/architecture"])).To(Equal("aarch64"))
			Expect(sc.Architecture()).To(Equal("aarch64"))
		})

		It("rejects an architecture the backend can't run before uploading anything", func() {
			builder.CheckGuestArchErr = errors.New("LXC can't run x86_64 stemcells on an aarch64 host")
			decompressed := false
			factory.DecompressImage = func(src, dst string) error { decompressed = true; return nil }
			_, err := factory.ImportFromPath("/tmp/stemcell.tgz", "x86_64")
			Expect(err).To(MatchError(ContainSubstring("can't run x86_64 stemcells")))
			Expect(decompressed).To(BeFalse())
			Expect(runner.PutContents).To(BeEmpty())
			Expect(builder.BuildStemcellDomainArch).To(BeEmpty())
		})

		It("fails when the libvirt host can't be read", func() {
			drv.HostErr = errors.New("connection lost")
			_, err := factory.ImportFromPath("/tmp/stemcell.tgz", "aarch64")
			Expect(err).To(MatchError(ContainSubstring("connection lost")))
		})

		It("leaves stemcells imported before this change (no file) to the host's architecture", func() {
			runner.GetErr = errors.New("no such file")
			runner.ExecuteFunc = func(path string, args ...string) (string, int, error) {
				Expect(append([]string{path}, args...)).To(Equal([]string{"test", "-e", "/store/stemcells/sc-old/architecture"}))
				return "", 1, errors.New("exit 1")
			}
			found, err := factory.Find(apiv1.NewStemcellCID("sc-old"))
			Expect(err).ToNot(HaveOccurred())
			Expect(found.Architecture()).To(Equal(""))
		})

		It("fails on a recorded architecture it doesn't know", func() {
			runner.GetResult = []byte("sparc")
			found, err := factory.Find(apiv1.NewStemcellCID("sc-odd"))
			Expect(err).ToNot(HaveOccurred())
			_, err = found.Architecture()
			Expect(err).To(MatchError(ContainSubstring("unsupported stemcell architecture")))
		})

		It("fails instead of guessing x86_64 when the recorded architecture can't be read", func() {
			runner.GetErr = errors.New("ssh: session failed")
			runner.ExecuteErr = errors.New("ssh: session failed")
			found, err := factory.Find(apiv1.NewStemcellCID("sc-new"))
			Expect(err).ToNot(HaveOccurred())
			_, err = found.Architecture()
			Expect(err).To(MatchError(ContainSubstring("Reading stemcell architecture")))
		})
	})
})
