package stemcell_test

import (
	"errors"
	"fmt"
	"os"
	"strings"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"
	boshsys "github.com/cloudfoundry/bosh-utils/system"

	driverfakes "bosh-libvirt-cpi/driver/fakes"
	"bosh-libvirt-cpi/stemcell"
	stemcellfakes "bosh-libvirt-cpi/stemcell/fakes"
)

var _ = Describe("stemcell.Factory", func() {
	var (
		uuidGen    *stemcellfakes.FakeUUIDGen
		compressor *stemcellfakes.FakeCompressor
		fakeFS     *stemcellfakes.FakeFS
		runner     *driverfakes.FakeRunner
		drv        *driverfakes.FakeDriver
		builder    *driverfakes.FakeDomainBuilder
		factory    stemcell.Factory
		logger     boshlog.Logger
	)

	BeforeEach(func() {
		logger = boshlog.NewLogger(boshlog.LevelNone)
		uuidGen = &stemcellfakes.FakeUUIDGen{GeneratedUUID: "uuid-1"}
		compressor = &stemcellfakes.FakeCompressor{}
		fakeFS = stemcellfakes.NewFakeFS(boshsys.NewOsFileSystem(logger))
		runner = &driverfakes.FakeRunner{}
		drv = &driverfakes.FakeDriver{}
		builder = &driverfakes.FakeDomainBuilder{
			DiskImageFormatResult:  "qcow2",
			BuildStemcellDomainXML: "<domain/>",
		}
		factory = stemcell.NewFactory(
			stemcell.FactoryOpts{DirPath: "/store/stemcells"},
			drv,
			builder,
			runner,
			fakeFS,
			uuidGen,
			compressor,
			logger,
		)
		factory.ConvertToQCOW2 = func(src, dst string) error { return nil }
		factory.DecompressImage = func(src, dst string) error { return nil }
	})

	AfterEach(func() {
		fakeFS.Cleanup()
	})

	Describe("ImportFromPath", func() {
		It("returns stemcell with 'sc-' prefixed ID on success", func() {
			sc, err := factory.ImportFromPath("/tmp/stemcell.tgz", "x86_64")
			Expect(err).ToNot(HaveOccurred())
			Expect(sc.ID().AsString()).To(Equal("sc-uuid-1"))
		})

		It("returns error when UUID generation fails", func() {
			uuidGen.GenerateErr = errors.New("uuid failure")
			_, err := factory.ImportFromPath("/tmp/stemcell.tgz", "x86_64")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("Generating stemcell id"))
		})

		It("returns error when Upload fails", func() {
			factory.ConvertToQCOW2 = func(src, dst string) error { return errors.New("upload failed") }
			_, err := factory.ImportFromPath("/tmp/stemcell.tgz", "x86_64")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("Converting stemcell image to qcow2"))
		})

		It("returns error when BuildStemcellDomain fails", func() {
			builder.BuildStemcellDomainErr = errors.New("build failed")
			_, err := factory.ImportFromPath("/tmp/stemcell.tgz", "x86_64")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("Building stemcell domain XML"))
		})

		It("returns error when DefineDomain fails", func() {
			drv.DefineDomainErr = errors.New("define failed")
			_, err := factory.ImportFromPath("/tmp/stemcell.tgz", "x86_64")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("Defining stemcell domain"))
		})
	})

	Describe("Find", func() {
		It("returns stemcell with the given CID", func() {
			sc, err := factory.Find(apiv1.NewStemcellCID("sc-abc"))
			Expect(err).ToNot(HaveOccurred())
			Expect(sc.ID().AsString()).To(Equal("sc-abc"))
		})
	})

	Describe("ImportFromPath (vmdk format)", func() {
		var (
			cmds      [][]string
			uploads   [][2]string
			infoJSON  string
			findOut   string
			tarList   string
			localPath string
			tmpFiles  []string
		)
		const dst = "/store/stemcells/sc-uuid-1/image.vmdk"
		const staging = dst + ".import"

		writeLocal := func(contents []byte) string {
			f, err := os.CreateTemp("", "stemcell-image")
			Expect(err).ToNot(HaveOccurred())
			_, err = f.Write(contents)
			Expect(err).ToNot(HaveOccurred())
			Expect(f.Close()).To(Succeed())
			tmpFiles = append(tmpFiles, f.Name())
			return f.Name()
		}
		info := func(path string, extents ...string) string {
			var ex []string
			for _, e := range extents {
				ex = append(ex, fmt.Sprintf(`{"filename": %q, "format": ""}`, e))
			}
			return fmt.Sprintf(`{"filename": %q, "format": "vmdk", "format-specific": {"type": "vmdk", "data": {"create-type": "streamOptimized", "extents": [%s]}}}`,
				path, strings.Join(ex, ","))
		}
		ran := func(cmd ...string) bool {
			for _, c := range cmds {
				if strings.Join(c, " ") == strings.Join(cmd, " ") {
					return true
				}
			}
			return false
		}

		BeforeEach(func() {
			builder.DiskImageFormatResult = "vmdk"
			cmds, uploads = nil, nil
			findOut = staging + "/image-disk1.vmdk\n"
			tarList = "image.ovf\nimage-disk1.vmdk\n"
			infoJSON = info(staging+"/image-disk1.vmdk", staging+"/image-disk1.vmdk")
			runner.UploadFunc = func(src, dst string) error {
				uploads = append(uploads, [2]string{src, dst})
				return nil
			}
			runner.ExecuteFunc = func(name string, args ...string) (string, int, error) {
				cmds = append(cmds, append([]string{name}, args...))
				switch {
				case name == "tar" && args[0] == "-tzf":
					return tarList, 0, nil
				case name == "find":
					return findOut, 0, nil
				case name == "qemu-img" && args[0] == "info":
					return infoJSON, 0, nil
				}
				return "", 0, nil
			}
			fakeFS.CopyFileErr = errors.New("nothing is written on the CPI's machine")
			// A vSphere stemcell's image: a gzipped tarball of image.ovf and a VMDK.
			localPath = writeLocal([]byte{0x1f, 0x8b, 0x08, 0x00})
		})

		AfterEach(func() {
			for _, f := range tmpFiles {
				_ = os.Remove(f)
			}
			tmpFiles = nil
		})

		It("unpacks the vSphere stemcell's VMDK on the libvirt host and converts it there", func() {
			_, err := factory.ImportFromPath(localPath, "")
			Expect(err).ToNot(HaveOccurred())

			Expect(uploads).To(Equal([][2]string{{localPath, staging + "/image.tgz"}}))
			src := staging + "/image-disk1.vmdk"
			Expect(ran("tar", "-xzf", staging+"/image.tgz", "-C", staging, "--", "image-disk1.vmdk")).To(BeTrue(), "only the VMDK member is extracted")
			Expect(ran("find", staging, "-maxdepth", "1", "-type", "f", "-name", "*.vmdk")).To(BeTrue(), "regular files only, no symlinks")
			Expect(ran("qemu-img", "info", "--output=json", "-f", "vmdk", src)).To(BeTrue())
			Expect(ran("qemu-img", "convert", "-f", "vmdk", "-O", "vmdk", src, dst)).To(BeTrue())
			Expect(ran("chmod", "0644", dst)).To(BeTrue())
			Expect(ran("rm", "-rf", staging)).To(BeTrue())
		})

		It("ignores what qemu-img and find print to stderr after their output", func() {
			// The runner returns stdout followed by stderr.
			infoJSON += "\nqemu-img: warning: something harmless\n"
			findOut += "\nfind: warning: something harmless\n"

			_, err := factory.ImportFromPath(localPath, "")
			Expect(err).ToNot(HaveOccurred())
			Expect(ran("qemu-img", "convert", "-f", "vmdk", "-O", "vmdk", staging+"/image-disk1.vmdk", dst)).To(BeTrue())
		})

		It("leaves nothing on the host when the import fails", func() {
			infoJSON = info(staging+"/image-disk1.vmdk", "/etc/shadow")

			_, err := factory.ImportFromPath(localPath, "")
			Expect(err).To(HaveOccurred())
			Expect(ran("rm", "-rf", "/store/stemcells/sc-uuid-1")).To(BeTrue())
		})

		It("takes an image that is a VMDK as it is", func() {
			localPath = writeLocal([]byte("KDMV"))
			infoJSON = info(staging+"/image.vmdk", staging+"/image.vmdk")

			_, err := factory.ImportFromPath(localPath, "")
			Expect(err).ToNot(HaveOccurred())
			Expect(uploads).To(Equal([][2]string{{localPath, staging + "/image.vmdk"}}))
			Expect(ran("qemu-img", "convert", "-f", "vmdk", "-O", "vmdk", staging+"/image.vmdk", dst)).To(BeTrue())
		})

		It("refuses a VMDK whose extent is another file on the host", func() {
			infoJSON = info(staging+"/image-disk1.vmdk", "/etc/shadow")

			_, err := factory.ImportFromPath(localPath, "")
			Expect(err).To(MatchError(ContainSubstring(`reads extent "/etc/shadow" outside its own file`)))
			for _, c := range cmds {
				Expect(c[:2]).ToNot(Equal([]string{"qemu-img", "convert"}))
			}
		})

		It("refuses a VMDK with a backing file", func() {
			infoJSON = strings.Replace(info(staging+"/image-disk1.vmdk", staging+"/image-disk1.vmdk"),
				`"format": "vmdk",`, `"format": "vmdk", "backing-filename": "/etc/shadow",`, 1)

			_, err := factory.ImportFromPath(localPath, "")
			Expect(err).To(MatchError(ContainSubstring("has a backing file")))
		})

		It("refuses an image that isn't a VMDK", func() {
			infoJSON = `{"filename": "x", "format": "qcow2"}`

			_, err := factory.ImportFromPath(localPath, "")
			Expect(err).To(MatchError(ContainSubstring("not a VMDK")))
		})

		It("extracts nothing when the tarball's VMDK is not a plain top-level file", func() {
			tarList = "../../etc/evil.vmdk\n/etc/abs.vmdk\nsub/dir.vmdk\nlink\n"
			_, err := factory.ImportFromPath(localPath, "")
			Expect(err).To(MatchError(ContainSubstring("found 0")))
			for _, c := range cmds {
				Expect(c[:2]).ToNot(Equal([]string{"tar", "-xzf"}))
			}
		})

		It("refuses a tarball without exactly one VMDK", func() {
			findOut = ""
			_, err := factory.ImportFromPath(localPath, "")
			Expect(err).To(MatchError(ContainSubstring("Expected one VMDK in the stemcell image (a vSphere stemcell), found 0")))

			findOut = staging + "/a.vmdk\n" + staging + "/b.vmdk\n"
			_, err = factory.ImportFromPath(localPath, "")
			Expect(err).To(MatchError(ContainSubstring("found 2")))
		})

		It("releases the stemcell's VMDK from VirtualBox when the stemcell is deleted", func() {
			sc, err := factory.Find(apiv1.NewStemcellCID("sc-uuid-1"))
			Expect(err).ToNot(HaveOccurred())
			Expect(sc.Delete()).To(Succeed())
			Expect(ran("VBoxManage", "closemedium", "disk", dst)).To(BeTrue())
			Expect(ran("rm", "-rf", "/store/stemcells/sc-uuid-1")).To(BeTrue())
		})
	})

	Describe("ImportFromPath (dir format)", func() {
		BeforeEach(func() {
			builder.DiskImageFormatResult = "dir"
		})

		It("uploads tarball to remote host and extracts via runner", func() {
			var uploadSrc, uploadDst string
			runner.UploadFunc = func(src, dst string) error {
				uploadSrc = src
				uploadDst = dst
				return nil
			}
			defer func() { runner.UploadFunc = nil }()

			var executedCmds []string
			runner.ExecuteFunc = func(name string, args ...string) (string, int, error) {
				executedCmds = append(executedCmds, name+" "+strings.Join(args, " "))
				return "", 0, nil
			}
			defer func() { runner.ExecuteFunc = nil }()

			sc, err := factory.ImportFromPath("/tmp/stemcell.tgz", "x86_64")
			Expect(err).ToNot(HaveOccurred())
			Expect(sc.ID().AsString()).To(Equal("sc-uuid-1"))
			Expect(uploadSrc).To(Equal("/tmp/stemcell.tgz"))
			Expect(uploadDst).To(HaveSuffix(".tgz"))

			tarCalled := false
			for _, cmd := range executedCmds {
				if strings.HasPrefix(cmd, "tar") && strings.Contains(cmd, uploadDst) {
					tarCalled = true
				}
			}
			Expect(tarCalled).To(BeTrue(), "tar must be called with the uploaded remoteTar path")
		})

		It("returns error when tarball upload to remote fails", func() {
			runner.UploadFunc = func(src, dst string) error {
				return errors.New("upload failed")
			}
			defer func() { runner.UploadFunc = nil }()

			_, err := factory.ImportFromPath("/tmp/stemcell.tgz", "x86_64")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("Uploading stemcell tarball to remote host"))
		})
	})

	Describe("ImportFromPath (ext4 format)", func() {
		BeforeEach(func() {
			builder.DiskImageFormatResult = "ext4"
			builder.BuildStemcellDomainXML = "<domain/>"
		})

		It("builds the ext4 image by extracting, formatting, mounting and copying the rootfs", func() {
			runner.UploadFunc = func(src, dst string) error { return nil }
			defer func() { runner.UploadFunc = nil }()

			var executedCmds []string
			runner.ExecuteFunc = func(name string, args ...string) (string, int, error) {
				executedCmds = append(executedCmds, name+" "+strings.Join(args, " "))
				// du -sm must return a parseable size so the ext4 image is sized.
				if name == "du" {
					return "500\t/store/stemcells/sc-uuid-1/image.ext4.rootfs", 0, nil
				}
				return "", 0, nil
			}
			defer func() { runner.ExecuteFunc = nil }()

			_, err := factory.ImportFromPath("/tmp/stemcell.tgz", "x86_64")
			Expect(err).ToNot(HaveOccurred())

			joined := strings.Join(executedCmds, "\n")
			Expect(joined).To(ContainSubstring("tar"), "rootfs tarball must be extracted")
			Expect(joined).To(ContainSubstring("du -sm"), "ext4 size must be derived from the rootfs")
			Expect(joined).To(ContainSubstring("mkfs.ext4 -F"), "ext4 image must be formatted")
			Expect(joined).To(ContainSubstring("mount -o loop"), "ext4 image must be mounted")
			Expect(joined).To(ContainSubstring("cp -a"), "rootfs must be copied into the ext4 image")
			Expect(joined).To(ContainSubstring("umount"), "ext4 image must be unmounted")
		})
	})
})
