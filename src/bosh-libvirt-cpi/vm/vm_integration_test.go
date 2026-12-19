//go:build integration

package vm_test

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	boshcmd "github.com/cloudfoundry/bosh-utils/fileutil"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"
	boshsys "github.com/cloudfoundry/bosh-utils/system"
	boshuuid "github.com/cloudfoundry/bosh-utils/uuid"
	libvirt "libvirt.org/go/libvirt"

	bdisk "bosh-libvirt-cpi/disk"
	"bosh-libvirt-cpi/driver"
	itest "bosh-libvirt-cpi/integrationtest"
	"bosh-libvirt-cpi/stemcell"
	bvm "bosh-libvirt-cpi/vm"
)

var _ = Describe("VM (integration)", func() {
	var (
		d           driver.Driver
		vmFactory   bvm.Factory
		diskFactory bdisk.Factory
		stemcellFac stemcell.Factory
		conn        *libvirt.Connect
		tmpDir      string
		logger      boshlog.Logger
	)

	BeforeEach(func() {
		uri := os.Getenv("LIBVIRT_URI")
		if uri == "" {
			itest.SkipUnlessLibvirtRequired("LIBVIRT_URI not set")
		}

		var err error
		conn, err = libvirt.NewConnect(uri)
		if err != nil {
			itest.SkipUnlessLibvirtRequired("libvirt connection unavailable: " + err.Error())
		}

		logger = boshlog.NewWriterLogger(boshlog.LevelDebug, os.Stderr)
		fs := boshsys.NewOsFileSystem(logger)
		uuidGen := boshuuid.NewGenerator()
		compressor := boshcmd.NewTarballCompressor(boshsys.NewExecCmdRunner(logger), fs)
		localRunner := driver.NewLocalRunner(fs, boshsys.NewExecCmdRunner(logger), logger)
		runner := driver.NewExpandingPathRunner(localRunner)
		domBuilder := itest.DomBuilderFromEnv()

		libvirtConn := driver.NewLibvirtConnImpl(conn)
		d = driver.NewLibvirtDriver(libvirtConn, domBuilder, logger)

		tmpDir, err = os.MkdirTemp("", "vm-integration-test")
		Expect(err).ToNot(HaveOccurred())
		// MkdirTemp creates 0700; QEMU runs as libvirt-qemu and must reach the
		// VM's disk images below it ("Cannot access storage file … Permission denied").
		Expect(os.Chmod(tmpDir, 0755)).To(Succeed())

		stemcellFac = stemcell.NewFactory(
			stemcell.FactoryOpts{DirPath: tmpDir + "/stemcells"},
			d, domBuilder, runner, fs, uuidGen, compressor, logger)

		diskFactory = bdisk.NewFactory(tmpDir+"/disks", uuidGen, d, runner, logger)

		agentOpts := apiv1.AgentOptions{
			Mbus: "https://mbus:password@0.0.0.0:6868",
		}
		vmFactory = bvm.NewFactory(
			bvm.FactoryOpts{DirPath: tmpDir + "/vms"},
			uuidGen, d, runner, domBuilder, diskFactory,
			agentOpts, apiv1.NewStemcellAPIVersion(&stubCallContext{version: 2}),
			logger)
	})

	AfterEach(func() {
		if conn != nil {
			conn.Close()
		}
		if tmpDir != "" {
			_ = os.RemoveAll(tmpDir)
		}
	})

	It("creates a VM, attaches a disk, reports it, detaches, and deletes", func() {
		// Checked here rather than in the outer BeforeEach so the vbox context
		// below (which uses VBOX_STEMCELL_VMDK instead) is not skipped. VBox
		// VMs can't attach persistent disks.
		if os.Getenv("STEMCELL_PATH") == "" {
			itest.SkipUnlessStemcellRequired("STEMCELL_PATH not set")
		}

		sc, err := stemcellFac.ImportFromPath(itest.StemcellForImport(tmpDir), itest.StemcellArchFromEnv())
		Expect(err).ToNot(HaveOccurred())
		defer sc.Delete()
		Expect(sc.Architecture()).To(Equal(itest.ExpectedGuestArch(d)))

		agentID := apiv1.NewAgentID("agent-integration-1")
		cloudProps := apiv1.CloudPropsImpl{RawMessage: json.RawMessage(`{"memory": 256, "cpus": 1, "ephemeral_disk": 1000}`)}

		v, err := vmFactory.Create(agentID, sc, cloudProps, apiv1.Networks{}, apiv1.VMEnv{})
		Expect(err).ToNot(HaveOccurred())
		defer v.Delete()
		Expect(v.ID().AsString()).To(HavePrefix("vm-"))

		// EXPECT_AGENT_LOG (LXC, where the VM's rootfs is a host directory):
		// the stemcell's bosh-agent must start in the guest and load the
		// settings the CPI injected. Without a director it then keeps retrying
		// the mbus, so "App setup" errors are the failure signal.
		if want := os.Getenv("EXPECT_AGENT_LOG"); want != "" {
			Expect(itest.Backend()).To(Equal("lxc"), "EXPECT_AGENT_LOG reads the agent log from the VM's rootfs directory, which only LXC has")
			agentLog := filepath.Join(tmpDir, "vms", v.ID().AsString(), "rootfs", "var", "vcap", "bosh", "log", "bosh-agent-init.log")
			readLog := func() string {
				b, _ := os.ReadFile(agentLog)
				return string(b)
			}
			deadline := time.Now().Add(3 * time.Minute)
			for !strings.Contains(readLog(), want) && time.Now().Before(deadline) {
				time.Sleep(2 * time.Second)
			}
			if !strings.Contains(readLog(), want) {
				dumpLXCGuest(conn, v.ID().AsString(), filepath.Join(tmpDir, "vms", v.ID().AsString(), "rootfs"))
				Fail(fmt.Sprintf("%q not in the guest's agent log after 3m (log: %q)", want, readLog()))
			}
			// Bootstrap must get past the ephemeral disk lookup without chasing
			// the host's image path, which the guest can't see (an agent with
			// virtio resolution waits for it; newer agents then abort).
			const pastEphemeralLookup = "Setting up ephemeral disk"
			deadline = time.Now().Add(time.Minute)
			for !strings.Contains(readLog(), pastEphemeralLookup) && time.Now().Before(deadline) {
				time.Sleep(2 * time.Second)
			}
			Expect(readLog()).To(ContainSubstring(pastEphemeralLookup), "agent bootstrap never got past the ephemeral disk lookup")
			Expect(readLog()).ToNot(ContainSubstring(filepath.Join(tmpDir, "disks")), "the guest's agent looked for a host disk path")
			time.Sleep(15 * time.Second)
			agentOutput := readLog()
			lines := strings.Split(strings.TrimSpace(agentOutput), "\n")
			if len(lines) > 40 {
				lines = lines[len(lines)-40:]
			}
			fmt.Fprintf(GinkgoWriter, "bosh-agent-init.log (tail):\n%s\n", strings.Join(lines, "\n"))
			Expect(agentOutput).ToNot(ContainSubstring("App setup"))
		}

		disk, err := diskFactory.Create(512)
		Expect(err).ToNot(HaveOccurred())
		defer disk.Delete()

		hint, err := v.AttachDisk(disk)
		Expect(err).ToNot(HaveOccurred())
		hintJSON, err := hint.MarshalJSON()
		Expect(err).ToNot(HaveOccurred())
		Expect(string(hintJSON)).ToNot(Equal("null"))
		Expect(string(hintJSON)).ToNot(BeEmpty())

		ids, err := v.DiskIDs()
		Expect(err).ToNot(HaveOccurred())
		Expect(ids).To(HaveLen(1))
		Expect(ids[0].AsString()).To(Equal(disk.ID().AsString()))

		err = v.DetachDisk(disk)
		Expect(err).ToNot(HaveOccurred())

		ids, err = v.DiskIDs()
		Expect(err).ToNot(HaveOccurred())
		Expect(ids).To(BeEmpty())
	})

	Context("vbox backend", func() {
		BeforeEach(func() {
			if !strings.HasPrefix(os.Getenv("LIBVIRT_URI"), "vbox:") {
				Skip("LIBVIRT_URI is not a vbox URI")
			}
			if os.Getenv("VBOX_STEMCELL_VMDK") == "" {
				Skip("VBOX_STEMCELL_VMDK not set")
			}
		})

		It("imports a VMDK stemcell, creates a VM on it and deletes both", func() {
			// Importing moves the image into the store, so import a copy.
			// VBOX_STEMCELL_VMDK is a VMDK or a vSphere stemcell's image tarball.
			image := filepath.Join(tmpDir, "stemcell-image")
			copyFile(os.Getenv("VBOX_STEMCELL_VMDK"), image)

			// "": the host's architecture, which VirtualBox runs natively.
			sc, err := stemcellFac.ImportFromPath(image, "")
			Expect(err).ToNot(HaveOccurred())
			// Safety nets for a failing spec; deleting again below is a no-op.
			defer sc.Delete() //nolint:errcheck

			cloudProps := apiv1.CloudPropsImpl{RawMessage: json.RawMessage(`{"memory": 256, "cpus": 1, "ephemeral_disk": 1000}`)}
			v, err := vmFactory.Create(apiv1.NewAgentID("agent-vbox-integration-1"), sc, cloudProps, apiv1.Networks{}, apiv1.VMEnv{})
			Expect(err).ToNot(HaveOccurred())
			defer v.Delete() //nolint:errcheck
			Expect(v.ID().AsString()).To(HavePrefix("vm-"))

			Expect(v.Delete()).To(Succeed())
			Expect(sc.Delete()).To(Succeed())
		})
	})
})

func copyFile(src, dst string) {
	in, err := os.Open(src) // #nosec G304 -- test input
	ExpectWithOffset(1, err).ToNot(HaveOccurred())
	defer in.Close()           //nolint:errcheck
	out, err := os.Create(dst) // #nosec G304 -- test-owned temp dir
	ExpectWithOffset(1, err).ToNot(HaveOccurred())
	defer out.Close() //nolint:errcheck
	_, err = io.Copy(out, in)
	ExpectWithOffset(1, err).ToNot(HaveOccurred())
}
