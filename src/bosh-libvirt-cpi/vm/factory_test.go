package vm_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	apiv1 "github.com/cloudfoundry/bosh-cpi-go/apiv1"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"

	bdisk "bosh-libvirt-cpi/disk"
	"bosh-libvirt-cpi/driver"
	driverfakes "bosh-libvirt-cpi/driver/fakes"
	stemcellfakes "bosh-libvirt-cpi/stemcell/fakes"
	"bosh-libvirt-cpi/vm"
)

// stubVMUUIDGen is a UUID generator for vm factory tests.
type stubVMUUIDGen struct {
	result string
	err    error
}

func (g *stubVMUUIDGen) Generate() (string, error) { return g.result, g.err }

// stubDiskUUIDGen is a UUID generator for the disk sub-factory.
type stubDiskUUIDGen struct {
	result string
	err    error
}

func (g *stubDiskUUIDGen) Generate() (string, error) { return g.result, g.err }

var _ = Describe("vm.Factory", func() {
	var (
		vmUUIDGen   *stubVMUUIDGen
		diskUUIDGen *stubDiskUUIDGen
		runner      *driverfakes.FakeRunner
		drv         *driverfakes.FakeDriver
		builder     *driverfakes.FakeDomainBuilder
		diskFactory bdisk.Factory
		factory     vm.Factory
		logger      boshlog.Logger
		stemcell    *stemcellfakes.FakeStemcell
		cloudProps  apiv1.VMCloudProps
		tmpDir      string
	)

	BeforeEach(func() {
		var err error
		tmpDir, err = os.MkdirTemp("", "vm-factory-test")
		Expect(err).ToNot(HaveOccurred())

		logger = boshlog.NewLogger(boshlog.LevelNone)
		vmUUIDGen = &stubVMUUIDGen{result: "uuid-vm-1"}
		diskUUIDGen = &stubDiskUUIDGen{result: "disk-uuid-1"}
		runner = &driverfakes.FakeRunner{}
		drv = &driverfakes.FakeDriver{
			// Make LookupDomain appear as "domain not found" so that
			// HaltIfRunning (called by cleanUpPartialCreate → Delete) returns
			// immediately instead of trying to call GetState on a nil domain.
			LookupDomainErr:          errors.New("domain not found"),
			IsMissingDomainErrResult: true,
		}
		builder = &driverfakes.FakeDomainBuilder{
			BuildDomainXML:        "<domain/>",
			DiskImageFormatResult: "qcow2",
		}

		diskFactory = bdisk.NewFactory(filepath.Join(tmpDir, "disks"), diskUUIDGen, drv, runner, logger)

		stemcell = stemcellfakes.NewFakeStemcell("sc-1")
		stemcell.ImagePathResult = "/stemcells/sc-1/image.qcow2"

		// CloudPropsImpl with an empty JSON object uses VMProps defaults.
		cloudProps = apiv1.CloudPropsImpl{RawMessage: json.RawMessage("{}")}

		factory = vm.NewFactory(
			vm.FactoryOpts{DirPath: filepath.Join(tmpDir, "vms")},
			vmUUIDGen,
			drv,
			runner,
			builder,
			diskFactory,
			apiv1.AgentOptions{Mbus: "nats://nats:nats-password@127.0.0.1:4222"},
			apiv1.NewStemcellAPIVersion(&stubCallContext{version: 2}),
			logger,
		)
	})

	AfterEach(func() {
		_ = os.RemoveAll(tmpDir)
	})

	Describe("Create", func() {
		It("returns VM with 'vm-' prefixed ID on success", func() {
			v, err := factory.Create(
				apiv1.NewAgentID("agent-1"),
				stemcell,
				cloudProps,
				apiv1.Networks{},
				apiv1.NewVMEnv(nil),
			)
			Expect(err).ToNot(HaveOccurred())
			Expect(v.ID().AsString()).To(Equal("vm-uuid-vm-1"))
		})

		It("propagates mbus from AgentOptions into the agent env", func() {
			v, err := factory.Create(
				apiv1.NewAgentID("agent-1"),
				stemcell,
				cloudProps,
				apiv1.Networks{},
				apiv1.NewVMEnv(nil),
			)
			Expect(err).ToNot(HaveOccurred())
			Expect(v).ToNot(BeNil())
			// Locate the env.json write among all Put calls.
			var envJSON []byte
			for path, contents := range runner.PutContents {
				if strings.HasSuffix(path, "env.json") {
					envJSON = contents
					break
				}
			}
			Expect(envJSON).ToNot(BeNil(), "env.json was never written")
			Expect(string(envJSON)).To(ContainSubstring("nats://nats:nats-password@127.0.0.1:4222"))
		})

		It("returns error when UUID generation fails", func() {
			vmUUIDGen.err = errors.New("uuid failure")
			_, err := factory.Create(
				apiv1.NewAgentID("agent-1"),
				stemcell,
				cloudProps,
				apiv1.Networks{},
				apiv1.NewVMEnv(nil),
			)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("Generating VM id"))
		})

		It("returns error when BuildDomain fails", func() {
			builder.BuildDomainErr = errors.New("build failed")
			_, err := factory.Create(
				apiv1.NewAgentID("agent-1"),
				stemcell,
				cloudProps,
				apiv1.Networks{},
				apiv1.NewVMEnv(nil),
			)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("Building domain XML"))
		})

		It("returns error when DefineDomain fails", func() {
			builder.BuildDomainXML = "<domain/>"
			drv.DefineDomainErr = errors.New("define failed")
			_, err := factory.Create(
				apiv1.NewAgentID("agent-1"),
				stemcell,
				cloudProps,
				apiv1.Networks{},
				apiv1.NewVMEnv(nil),
			)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("Defining domain"))
		})
	})

	Describe("Find", func() {
		It("returns VM with the given CID", func() {
			v, err := factory.Find(apiv1.NewVMCID("vm-xyz"))
			Expect(err).ToNot(HaveOccurred())
			Expect(v.ID().AsString()).To(Equal("vm-xyz"))
		})
	})

	Describe("injectMbusCert", func() {
		It("preserves existing mbus.url when injecting cert", func() {
			f := vm.NewFactory(
				vm.FactoryOpts{DirPath: tmpDir},
				vmUUIDGen, drv, runner,
				&driverfakes.FakeDomainBuilder{DiskImageFormatResult: "qcow2"},
				diskFactory,
				apiv1.AgentOptions{Mbus: "nats://127.0.0.1:4222"},
				apiv1.NewStemcellAPIVersion(&stubCallContext{version: 2}),
				logger,
			)

			// env JSON with mbus.url already set
			envWithURL := []byte(`{
				"env": {
					"bosh": {
						"mbus": {
							"url": "nats://nats:secret@192.168.0.1:4222"
						}
					}
				}
			}`)

			result := f.InjectMbusCertForTest(envWithURL)

			var m map[string]interface{}
			Expect(json.Unmarshal(result, &m)).To(Succeed())
			env := m["env"].(map[string]interface{})
			bosh := env["bosh"].(map[string]interface{})
			mbus := bosh["mbus"].(map[string]interface{})

			Expect(mbus["cert"]).ToNot(BeNil())
			Expect(mbus["url"]).To(Equal("nats://nats:secret@192.168.0.1:4222"))
		})
	})

	Describe("Create (LXC dir branch)", func() {
		BeforeEach(func() {
			builder.DiskImageFormatResult = "dir"
			stemcell.ImagePathResult = filepath.Join(tmpDir, "stemcells", "sc-1")
		})

		It("gives the agent no ephemeral disk, not the host image path", func() {
			// An LXC guest has no ephemeral block device, and the image path on
			// the host doesn't exist inside it. An agent with virtio resolution
			// looks that path up at bootstrap: v2.824.0 waits 30s, newer agents
			// wait 60s and then abort bootstrap. An empty hint means "no
			// ephemeral disk", so /var/vcap/data stays on the rootfs.
			_, err := factory.Create(apiv1.NewAgentID("agent-1"), stemcell, cloudProps, apiv1.Networks{}, apiv1.NewVMEnv(nil))
			Expect(err).ToNot(HaveOccurred())
			env := string(runner.PutContents[filepath.Join(tmpDir, "vms/vm-uuid-vm-1/rootfs/var/vcap/bosh/warden-cpi-agent-env.json")])
			Expect(env).To(ContainSubstring(`"ephemeral":""`))
			Expect(env).ToNot(ContainSubstring(filepath.Join(tmpDir, "disks")))
		})
	})

	Describe("Create (vmdk/VBox branch)", func() {
		var (
			vboxBuilder *driverfakes.FakeDomainBuilder
			vmDir       string
			calls       [][]string
		)

		createVM := func() error {
			_, err := factory.Create(
				apiv1.NewAgentID("agent-1"),
				stemcell,
				cloudProps,
				apiv1.Networks{},
				apiv1.NewVMEnv(nil),
			)
			return err
		}

		BeforeEach(func() {
			vboxBuilder = &driverfakes.FakeDomainBuilder{
				BuildDomainXML:        "<domain/>",
				DiskImageFormatResult: "vmdk",
				EphemeralDiskResult:   driver.EphemeralDiskLayout{ImageFormat: "vmdk", Hint: "1"},
			}
			factory = vm.NewFactory(
				vm.FactoryOpts{DirPath: filepath.Join(tmpDir, "vms")},
				vmUUIDGen,
				drv,
				runner,
				vboxBuilder,
				diskFactory,
				apiv1.AgentOptions{Mbus: "nats://nats:nats-password@127.0.0.1:4222"},
				apiv1.NewStemcellAPIVersion(&stubCallContext{version: 2}),
				logger,
			)
			stemcell.ImagePathResult = "/stemcells/sc-1/image.vmdk"
			vmDir = filepath.Join(tmpDir, "vms", "vm-uuid-vm-1")
			calls = nil
			runner.ExecuteFunc = func(path string, args ...string) (string, int, error) {
				calls = append(calls, append([]string{path}, args...))
				return "", 0, nil
			}
		})

		It("writes env.iso to the VM store once, before the domain is defined", func() {
			drv.DefineDomainErr = errors.New("define failed")
			Expect(createVM()).To(MatchError(ContainSubstring("Defining domain")))

			isoPath := filepath.Join(vmDir, "env.iso")
			Expect(runner.PutContents[isoPath]).ToNot(BeEmpty())
			Expect(runner.PutCalls).To(ContainElement(isoPath))
			n := 0
			for _, p := range runner.PutCalls {
				if p == isoPath {
					n++
				}
			}
			Expect(n).To(Equal(1))
		})

		It("keeps the injected blobstore and mbus cert in env.json and env.iso", func() {
			// env.iso is written from env.json, as on every later disk change;
			// the keys injected for the bootstrap agent must be in both.
			Expect(createVM()).To(Succeed())

			for _, name := range []string{"env.json", "env.iso"} {
				contents := string(runner.PutContents[filepath.Join(vmDir, name)])
				Expect(contents).To(ContainSubstring(`"blobstore"`), name)
				Expect(contents).To(ContainSubstring(`"blobstore_path"`), name)
				Expect(contents).To(ContainSubstring(`"cert"`), name)
			}
		})

		It("creates the ephemeral disk as a VMDK and hints it as SCSI target 1", func() {
			Expect(createVM()).To(Succeed())

			Expect(calls).To(ContainElement(And(
				HaveLen(6),
				WithTransform(func(c []string) []string { return c[:4] }, Equal([]string{"qemu-img", "create", "-f", "vmdk"})),
			)))
			env := string(runner.PutContents[filepath.Join(vmDir, "env.iso")])
			Expect(env).To(ContainSubstring(`"ephemeral":"1"`))
			Expect(env).ToNot(ContainSubstring(filepath.Join(tmpDir, "disks")))
		})

		It("gives the VM a differencing root disk on the stemcell's VMDK instead of a copy", func() {
			Expect(createVM()).To(Succeed())

			rootDisk := filepath.Join(vmDir, "root.vdi")
			Expect(calls).To(ContainElement([]string{
				"VBoxManage", "createmedium", "disk",
				"--diffparent", "/stemcells/sc-1/image.vmdk",
				"--filename", rootDisk,
				"--format", "VDI",
			}))
			for _, c := range calls {
				Expect(c).ToNot(ContainElement("convert"), "no copy of the stemcell")
			}
			Expect(vboxBuilder.BuildDomainDisks.RootDisk).To(Equal(rootDisk))
			Expect(vboxBuilder.BuildDomainDisks.EphemeralDisk).To(HaveSuffix("disk.img"))
			Expect(vboxBuilder.BuildDomainDisks.ConfigDisk).To(Equal(filepath.Join(vmDir, "env.iso")))
		})

		It("fails and releases the root disk when the domain can't be created", func() {
			runner.ExecuteFunc = func(path string, args ...string) (string, int, error) {
				calls = append(calls, append([]string{path}, args...))
				if path == "VBoxManage" && args[0] == "createmedium" {
					return "boom", 1, errors.New("createmedium failed")
				}
				return "", 0, nil
			}
			Expect(createVM()).To(MatchError(ContainSubstring("Creating root disk from stemcell")))
			Expect(calls).To(ContainElement([]string{"VBoxManage", "closemedium", "disk", filepath.Join(vmDir, "root.vdi")}))
		})
	})

	Describe("Create (ext4 branch)", func() {
		var ext4Builder *driverfakes.FakeDomainBuilder

		BeforeEach(func() {
			ext4Builder = &driverfakes.FakeDomainBuilder{
				BuildDomainXML:        "<domain/>",
				DiskImageFormatResult: "ext4",
				EphemeralDiskResult:   driver.EphemeralDiskLayout{ImageFormat: "qcow2", Hint: "/dev/vdb"},
			}
			factory = vm.NewFactory(
				vm.FactoryOpts{DirPath: filepath.Join(tmpDir, "vms")},
				vmUUIDGen,
				drv,
				runner,
				ext4Builder,
				diskFactory,
				apiv1.AgentOptions{Mbus: "nats://nats:nats-password@127.0.0.1:4222"},
				apiv1.NewStemcellAPIVersion(&stubCallContext{version: 2}),
				logger,
			)
		})

		It("returns error when mount fails", func() {
			// Make the runner fail specifically for "mount" so the ext4 injection
			// path returns an error at the mount step.
			runner.ExecuteFunc = func(name string, args ...string) (string, int, error) {
				if name == "mount" {
					return "no loop devices", 1, errors.New("mount failed")
				}
				return "", 0, nil
			}
			defer func() { runner.ExecuteFunc = nil }()

			stemcell.ImagePathResult = filepath.Join(tmpDir, "stemcell.img")
			_ = os.WriteFile(stemcell.ImagePathResult, []byte("fake-ext4"), 0644)

			_, err := factory.Create(
				apiv1.NewAgentID("agent-1"),
				stemcell,
				cloudProps,
				apiv1.Networks{},
				apiv1.NewVMEnv(nil),
			)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("Mounting ext4 for VM injection"))
		})

		Describe("guest architecture", func() {
			createVM := func() error {
				stemcellImg := filepath.Join(tmpDir, "stemcell.img")
				_ = os.WriteFile(stemcellImg, []byte("fake"), 0644)
				stemcell.ImagePathResult = stemcellImg
				_, err := factory.Create(apiv1.NewAgentID("agent-1"), stemcell, cloudProps, apiv1.Networks{}, apiv1.NewVMEnv(nil))
				return err
			}

			// commands records every runner command; ephemeral disks are created
			// with qemu-img and removed with rm -rf.
			var commands []string
			BeforeEach(func() {
				commands = nil
				runner.ExecuteFunc = func(name string, args ...string) (string, int, error) {
					commands = append(commands, strings.Join(append([]string{name}, args...), " "))
					return "", 0, nil
				}
			})
			AfterEach(func() { runner.ExecuteFunc = nil })
			ran := func(prefix string) bool {
				for _, c := range commands {
					if strings.HasPrefix(c, prefix) {
						return true
					}
				}
				return false
			}

			It("builds the domain for the stemcell's architecture on the libvirt host", func() {
				stemcell.ArchitectureResult = "aarch64"
				drv.HostResult = driver.Host{Arch: "x86_64", KVM: true}
				Expect(createVM()).To(Succeed())
				Expect(ext4Builder.CheckGuestArchCalls).To(Equal([]string{"aarch64"}))
				Expect(ext4Builder.BuildDomainProps.Arch).To(Equal("aarch64"))
				Expect(ext4Builder.BuildDomainProps.Host).To(Equal(driver.Host{Arch: "x86_64", KVM: true}))
			})

			It("runs a stemcell that doesn't record its architecture on the host's", func() {
				drv.HostResult = driver.Host{Arch: "aarch64", KVM: true}
				Expect(createVM()).To(Succeed())
				Expect(ext4Builder.BuildDomainProps.Arch).To(Equal("aarch64"))
			})

			It("keeps x86_64 stemcells on x86_64", func() {
				stemcell.ArchitectureResult = "x86_64"
				Expect(createVM()).To(Succeed())
				Expect(ext4Builder.BuildDomainProps.Arch).To(Equal("x86_64"))
			})

			It("rejects an architecture the backend can't run before creating any disk", func() {
				ext4Builder.CheckGuestArchErr = errors.New("LXC can't run aarch64 stemcells on an x86_64 host")
				err := createVM()
				Expect(err).To(MatchError(ContainSubstring("can't run aarch64 stemcells")))
				Expect(ran("qemu-img create")).To(BeFalse(), "no ephemeral disk: %v", commands)
				Expect(ran("mkdir")).To(BeFalse(), "nothing created: %v", commands)
				Expect(drv.DefineDomainXML).To(BeEmpty())
			})

			It("fails before creating any disk when the host can't be read", func() {
				drv.HostErr = errors.New("connection lost")
				err := createVM()
				Expect(err).To(MatchError(ContainSubstring("libvirt host")))
				Expect(ran("qemu-img create")).To(BeFalse())
				Expect(drv.DefineDomainXML).To(BeEmpty())
			})

			It("fails before creating any disk when the stemcell architecture can't be read", func() {
				stemcell.ArchitectureErr = errors.New("ssh: session failed")
				err := createVM()
				Expect(err).To(MatchError(ContainSubstring("stemcell architecture")))
				Expect(ran("qemu-img create")).To(BeFalse())
				Expect(drv.DefineDomainXML).To(BeEmpty())
			})

			It("says the architecture was assumed when the stemcell doesn't declare one", func() {
				drv.HostResult = driver.Host{Arch: "aarch64", KVM: true}
				ext4Builder.CheckGuestArchErr = errors.New("aarch64 stemcells need the QEMU kernel-boot backend")
				err := createVM()
				Expect(err).To(MatchError(ContainSubstring("doesn't declare its architecture, so the libvirt host's aarch64 was assumed")))
			})

			It("keeps the agent's ephemeral disk hint the guest device, not the host image path", func() {
				Expect(createVM()).To(Succeed())
				env := string(runner.PutContents[filepath.Join(tmpDir, "vms", "vm-uuid-vm-1", "env.json")])
				Expect(env).To(ContainSubstring(`"/dev/vdb"`))
				Expect(env).ToNot(ContainSubstring(filepath.Join(tmpDir, "disks")))
			})

			It("keeps the ephemeral disk when the half-created VM can't be removed", func() {
				ext4Builder.BuildDomainErr = errors.New("build failed")
				vmDir := filepath.Join(tmpDir, "vms", "vm-uuid-vm-1")
				runner.ExecuteFunc = func(name string, args ...string) (string, int, error) {
					cmd := strings.Join(append([]string{name}, args...), " ")
					commands = append(commands, cmd)
					if cmd == "rm -rf "+vmDir {
						return "", 1, errors.New("device busy")
					}
					return "", 0, nil
				}
				Expect(createVM()).To(MatchError(ContainSubstring("Building domain XML")))
				Expect(ran("rm -rf "+filepath.Join(tmpDir, "disks"))).To(BeFalse(), "a domain that may still exist keeps its disk: %v", commands)
			})

			It("removes the ephemeral disk when a later step fails", func() {
				ext4Builder.BuildDomainErr = errors.New("build failed")
				Expect(createVM()).To(MatchError(ContainSubstring("Building domain XML")))
				Expect(ran("qemu-img create")).To(BeTrue())
				Expect(ran("rm -rf "+filepath.Join(tmpDir, "disks", "disk-disk-uuid-1"))).To(BeTrue(), "ephemeral disk removed: %v", commands)
			})
		})

		Describe("guest config for hot-plugged persistent disks", func() {
			var agentJSONPath string

			// The warden-boshlite stemcell's agent.json (stemcell builder base_warden stage).
			const wardenAgentJSON = `{
  "Platform": {"Linux": {
    "UseDefaultTmpDir": true,
    "UsePreformattedPersistentDisk": true,
    "BindMountPersistentDisk": true,
    "SkipDiskSetup": true,
    "UseMonitIptablesFirewall": true
  }},
  "Infrastructure": {"Settings": {"Sources": [{"Type": "File", "SettingsPath": "/var/vcap/bosh/warden-cpi-agent-env.json"}]}}
}`

			createVM := func() error {
				stemcellImg := filepath.Join(tmpDir, "stemcell.img")
				_ = os.WriteFile(stemcellImg, []byte("fake"), 0644)
				stemcell.ImagePathResult = stemcellImg
				_, err := factory.Create(apiv1.NewAgentID("agent-1"), stemcell, cloudProps, apiv1.Networks{}, apiv1.NewVMEnv(nil))
				return err
			}

			BeforeEach(func() {
				agentJSONPath = filepath.Join(tmpDir, "vms/vm-uuid-vm-1/rootfs.img.mnt/var/vcap/bosh/agent.json")
			})

			It("switches the agent from warden bind mounts to virtio block devices", func() {
				runner.PutContents = map[string][]byte{agentJSONPath: []byte(wardenAgentJSON)}
				Expect(createVM()).To(Succeed())

				var cfg map[string]interface{}
				Expect(json.Unmarshal(runner.PutContents[agentJSONPath], &cfg)).To(Succeed())
				linux := cfg["Platform"].(map[string]interface{})["Linux"].(map[string]interface{})
				Expect(linux["BindMountPersistentDisk"]).To(Equal(false))
				Expect(linux["UsePreformattedPersistentDisk"]).To(Equal(false))
				Expect(linux["DevicePathResolutionType"]).To(Equal("virtio"))
				// The agent globs /dev/disk/by-id/<transformed disk CID>; virtio
				// exposes only the first 20 chars as virtio-<serial>.
				Expect(linux["DiskIDTransformPattern"]).To(Equal("^(.{20}).*$"))
				Expect(linux["DiskIDTransformReplacement"]).To(Equal("virtio-${1}"))
				Expect(linux["SkipDiskSetup"]).To(Equal(true))
				Expect(linux["UseMonitIptablesFirewall"]).To(Equal(true))
				Expect(cfg["Infrastructure"]).ToNot(BeNil())
			})

			It("still creates the VM when agent.json is unreadable", func() {
				runner.PutContents = map[string][]byte{agentJSONPath: []byte("not json")}
				Expect(createVM()).To(Succeed())
				Expect(runner.PutContents[agentJSONPath]).To(Equal([]byte("not json")))
			})

			It("hints the ephemeral disk as the guest device /dev/vdb, not the host image path", func() {
				// With virtio resolution the agent must find the ephemeral disk in
				// the guest at bootstrap, or it aborts (GetEphemeralDiskPath).
				// The guest reads the settings file injected into its rootfs (the
				// host-side store env.json is not visible to it).
				Expect(createVM()).To(Succeed())
				env := string(runner.PutContents[filepath.Join(tmpDir, "vms/vm-uuid-vm-1/rootfs.img.mnt/var/vcap/bosh/warden-cpi-agent-env.json")])
				Expect(env).To(ContainSubstring(`"ephemeral":"/dev/vdb"`))
				Expect(env).ToNot(ContainSubstring(filepath.Join(tmpDir, "disks")))
			})

			It("creates the /dev/fd and std stream links that bash process substitution needs", func() {
				Expect(createVM()).To(Succeed())
				initScript := string(runner.PutContents[filepath.Join(tmpDir, "vms/vm-uuid-vm-1/rootfs.img.mnt/bosh-init")])
				Expect(initScript).To(ContainSubstring("ln -sfn /proc/self/fd /dev/fd"))
				Expect(initScript).To(ContainSubstring("ln -sfn /proc/self/fd/0 /dev/stdin"))
				Expect(initScript).To(ContainSubstring("ln -sfn /proc/self/fd/1 /dev/stdout"))
				Expect(initScript).To(ContainSubstring("ln -sfn /proc/self/fd/2 /dev/stderr"))
			})

			It("passes the ephemeral image's format to the domain (raw when qemu-img was missing)", func() {
				runner.ExecuteFunc = func(name string, args ...string) (string, int, error) {
					if name == "qemu-img" {
						return "", 127, errors.New("qemu-img: not found") // dd fallback image
					}
					return "", 0, nil
				}
				defer func() { runner.ExecuteFunc = nil }()
				Expect(createVM()).To(Succeed())
				Expect(ext4Builder.BuildDomainDisks.EphemeralFormat).To(Equal("raw"))
			})

			It("pre-creates /var/vcap/store owned by vcap (uid 1000), like the LXC rootfs", func() {
				var cmds []string
				runner.ExecuteFunc = func(name string, args ...string) (string, int, error) {
					cmds = append(cmds, name+" "+strings.Join(args, " "))
					return "", 0, nil
				}
				defer func() { runner.ExecuteFunc = nil }()
				Expect(createVM()).To(Succeed())
				store := filepath.Join(tmpDir, "vms/vm-uuid-vm-1/rootfs.img.mnt/var/vcap/store")
				Expect(cmds).To(ContainElement("mkdir -p " + store))
				Expect(cmds).To(ContainElement("chown 1000:1000 " + store))
			})

			It("does not mount a tmpfs over /var/vcap/store in /bosh-init", func() {
				Expect(createVM()).To(Succeed())
				initScript := string(runner.PutContents[filepath.Join(tmpDir, "vms/vm-uuid-vm-1/rootfs.img.mnt/bosh-init")])
				Expect(initScript).To(ContainSubstring("mkdir -p /var/vcap/store"))
				Expect(initScript).ToNot(MatchRegexp(`tmpfs\s+/var/vcap/store`))
			})
		})

		It("runs through ext4 injection without error when all commands succeed", func() {
			stemcellImg := filepath.Join(tmpDir, "stemcell.img")
			_ = os.WriteFile(stemcellImg, []byte("fake"), 0644)
			stemcell.ImagePathResult = stemcellImg

			_, err := factory.Create(
				apiv1.NewAgentID("agent-1"),
				stemcell,
				cloudProps,
				apiv1.Networks{},
				apiv1.NewVMEnv(nil),
			)
			// AsBytes() on a real AgentEnv never fails with valid inputs; this test
			// exercises the AsBytes error-check branch via the happy path - a failure
			// from AsBytes would surface as an unexpected error here.
			Expect(err).ToNot(HaveOccurred())
		})

		It("uses truncate+losetup+e2fsck+resize2fs to grow ext4 and clears needs_recovery via e2fsck post-umount", func() {
			var executedCmds []string
			runner.ExecuteFunc = func(name string, args ...string) (string, int, error) {
				cmd := name + " " + strings.Join(args, " ")
				executedCmds = append(executedCmds, cmd)
				if name == "losetup" && len(args) >= 2 && args[0] == "-f" && args[1] == "--show" {
					return "/dev/loop7\n", 0, nil
				}
				return "", 0, nil
			}
			defer func() { runner.ExecuteFunc = nil }()

			stemcellImg := filepath.Join(tmpDir, "stemcell.img")
			_ = os.WriteFile(stemcellImg, []byte("fake"), 0644)
			stemcell.ImagePathResult = stemcellImg

			_, err := factory.Create(
				apiv1.NewAgentID("agent-1"),
				stemcell,
				cloudProps,
				apiv1.Networks{},
				apiv1.NewVMEnv(nil),
			)
			Expect(err).ToNot(HaveOccurred())

			vmImg := filepath.Join(tmpDir, "vms/vm-uuid-vm-1/rootfs.img")
			truncateIdx := -1
			losetupAttachIdx := -1   // losetup for mount loop
			e2fsckPreResizeIdx := -1 // e2fsck on /dev/loop7 before resize2fs
			resizeLoopIdx := -1
			mountLoopIdx := -1
			syncBeforeUmountIdx := -1
			umountIdx := -1
			rmdirIdx := -1
			losetupDetachIdx := -1      // losetup -d /dev/loop7
			e2fsckPostUmountIdx := -1   // e2fsck on raw file after losetup-d
			debugfsCalled := false      // debugfs must NOT be called (re-sets needs_recovery via journal)
			tune2fsClearCalled := false // tune2fs -O ^needs_recovery MUST be called as primary clear
			qemuImgResizeCalled := false
			rmrfCalled := false
			cleanLoopAttachCalled := false // must NOT be called
			for i, cmd := range executedCmds {
				if cmd == "truncate -s 65G "+vmImg {
					truncateIdx = i
				}
				if cmd == "losetup -f --show "+vmImg {
					if losetupAttachIdx < 0 {
						losetupAttachIdx = i
					} else {
						cleanLoopAttachCalled = true
					}
				}
				if cmd == "e2fsck -fy /dev/loop7" {
					e2fsckPreResizeIdx = i
				}
				if cmd == "resize2fs -f /dev/loop7" {
					resizeLoopIdx = i
				}
				if cmd == "mount /dev/loop7 "+vmImg+".mnt" {
					mountLoopIdx = i
				}
				if strings.TrimSpace(cmd) == "sync" && mountLoopIdx >= 0 && umountIdx < 0 {
					syncBeforeUmountIdx = i
				}
				if cmd == "umount "+vmImg+".mnt" {
					umountIdx = i
				}
				if cmd == "rmdir "+vmImg+".mnt" {
					rmdirIdx = i
				}
				if cmd == "losetup -d /dev/loop7" {
					losetupDetachIdx = i
				}
				if cmd == "e2fsck -fy "+vmImg {
					e2fsckPostUmountIdx = i
				}
				if cmd == "debugfs -w -R feature -needs_recovery "+vmImg {
					debugfsCalled = true
				}
				if cmd == "tune2fs -O ^needs_recovery "+vmImg {
					tune2fsClearCalled = true
				}
				if strings.HasPrefix(cmd, "qemu-img resize") {
					qemuImgResizeCalled = true
				}
				if strings.HasPrefix(cmd, "rm -rf") && strings.Contains(cmd, ".mnt") {
					rmrfCalled = true
				}
			}

			Expect(truncateIdx).To(BeNumerically(">=", 0), "truncate must be called")
			Expect(losetupAttachIdx).To(BeNumerically(">=", 0), "losetup -f --show (mount loop) must be called")
			Expect(e2fsckPreResizeIdx).To(BeNumerically(">=", 0), "e2fsck -fy on /dev/loop7 before resize2fs must be called")
			Expect(resizeLoopIdx).To(BeNumerically(">=", 0), "resize2fs -f on loop device must be called")
			Expect(mountLoopIdx).To(BeNumerically(">=", 0), "mount of loop device must be called")
			Expect(syncBeforeUmountIdx).To(BeNumerically(">=", 0), "sync must be called after mount and before umount")
			Expect(umountIdx).To(BeNumerically(">=", 0), "umount must be called")
			Expect(rmdirIdx).To(BeNumerically(">=", 0), "rmdir of mount point must be called (not rm -rf)")
			Expect(losetupDetachIdx).To(BeNumerically(">=", 0), "losetup -d /dev/loop7 must be called")
			Expect(e2fsckPostUmountIdx).To(BeNumerically(">=", 0), "e2fsck -fy on raw file after losetup-d must be called to clear needs_recovery")
			Expect(debugfsCalled).To(BeFalse(), "debugfs must not be called (it re-sets needs_recovery via journal replay)")
			Expect(tune2fsClearCalled).To(BeTrue(), "tune2fs -O ^needs_recovery must be called as primary needs_recovery clear")
			Expect(cleanLoopAttachCalled).To(BeFalse(), "no second losetup attach (clean loop eliminated)")
			Expect(truncateIdx).To(BeNumerically("<", losetupAttachIdx), "truncate before losetup attach")
			Expect(losetupAttachIdx).To(BeNumerically("<", e2fsckPreResizeIdx), "losetup attach before pre-resize e2fsck")
			Expect(e2fsckPreResizeIdx).To(BeNumerically("<", resizeLoopIdx), "e2fsck before resize2fs")
			Expect(resizeLoopIdx).To(BeNumerically("<", mountLoopIdx), "resize2fs before mount")
			Expect(mountLoopIdx).To(BeNumerically("<", syncBeforeUmountIdx), "mount before pre-umount sync")
			Expect(syncBeforeUmountIdx).To(BeNumerically("<", umountIdx), "sync before umount")
			Expect(umountIdx).To(BeNumerically("<", rmdirIdx), "umount before rmdir")
			Expect(umountIdx).To(BeNumerically("<", losetupDetachIdx), "umount before losetup detach")
			Expect(losetupDetachIdx).To(BeNumerically("<", e2fsckPostUmountIdx), "losetup detach before post-umount e2fsck")
			Expect(qemuImgResizeCalled).To(BeFalse(), "qemu-img resize must not be called")
			Expect(rmrfCalled).To(BeFalse(), "rm -rf on mount point must not be called (use rmdir)")
		})
	})
})
