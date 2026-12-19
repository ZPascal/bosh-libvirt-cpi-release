package driver_test

import (
	"errors"
	"strings"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	boshlog "github.com/cloudfoundry/bosh-utils/logger"
	libvirt "libvirt.org/go/libvirt"

	"bosh-libvirt-cpi/driver"
	"bosh-libvirt-cpi/driver/fakes"
)

var _ = Describe("LibvirtDriver", func() {
	var (
		conn    *fakes.FakeLibvirtConn
		builder *fakes.FakeDomainBuilder
		d       driver.LibvirtDriver
		logger  boshlog.Logger
	)

	BeforeEach(func() {
		logger = boshlog.NewLogger(boshlog.LevelNone)
		conn = &fakes.FakeLibvirtConn{}
		builder = &fakes.FakeDomainBuilder{}
		d = driver.NewLibvirtDriver(conn, builder, logger).WithReconnectDelay(0)
	})

	Describe("DefineDomain", func() {
		It("calls DomainDefineXML with the provided XML", func() {
			err := d.DefineDomain("<domain/>")
			Expect(err).ToNot(HaveOccurred())
			Expect(conn.DomainDefineXMLArg).To(Equal("<domain/>"))
		})

		It("returns error when DomainDefineXML fails", func() {
			conn.DomainDefineXMLErr = errors.New("define failed")
			err := d.DefineDomain("<domain/>")
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("LookupDomain", func() {
		It("returns error when LookupDomainByName fails", func() {
			conn.LookupDomainByNameErr = errors.New("domain not found")
			_, err := d.LookupDomain("missing")
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("IsMissingDomainErr", func() {
		It("returns true for a libvirt ERR_NO_DOMAIN error", func() {
			err := libvirt.Error{Code: libvirt.ERR_NO_DOMAIN}
			Expect(d.IsMissingDomainErr(err)).To(BeTrue())
		})

		It("returns false for a generic error", func() {
			Expect(d.IsMissingDomainErr(errors.New("something else"))).To(BeFalse())
		})

		It("returns false for nil", func() {
			Expect(d.IsMissingDomainErr(nil)).To(BeFalse())
		})
	})

	Describe("DestroyDomain", func() {
		It("returns error when domain not found", func() {
			conn.LookupDomainByNameErr = errors.New("not found")
			Expect(d.DestroyDomain("vm-1")).To(HaveOccurred())
		})

		It("returns error when lookup returns nil domain with no error", func() {
			// FakeLibvirtConn returns (nil, nil) by default
			Expect(d.DestroyDomain("vm-1")).To(HaveOccurred())
		})

		Context("when libvirtd drops the connection", func() {
			connLost := libvirt.Error{Code: libvirt.ERR_SYSTEM_ERROR, Domain: libvirt.FROM_RPC}

			It("reconnects and treats a now-missing domain as success", func() {
				conn.LookupDomainByNameErr = connLost
				conn.OnReconnect = func() {
					conn.LookupDomainByNameErr = libvirt.Error{Code: libvirt.ERR_NO_DOMAIN}
				}
				Expect(d.DestroyDomain("vm-1")).To(Succeed())
				Expect(conn.ReconnectCalls).To(Equal(1))
			})

			It("gives up after 6 failed reconnects", func() {
				conn.LookupDomainByNameErr = connLost
				conn.ReconnectErr = errors.New("still down")
				Expect(d.DestroyDomain("vm-1")).To(HaveOccurred())
				Expect(conn.ReconnectCalls).To(Equal(6))
			})

			It("also reconnects on 'client socket is closed'", func() {
				conn.LookupDomainByNameErr = libvirt.Error{Code: libvirt.ERR_INTERNAL_ERROR, Domain: libvirt.FROM_RPC}
				conn.OnReconnect = func() {
					conn.LookupDomainByNameErr = libvirt.Error{Code: libvirt.ERR_NO_DOMAIN}
				}
				Expect(d.DestroyDomain("vm-1")).To(Succeed())
				Expect(conn.ReconnectCalls).To(Equal(1))
			})

			It("keeps the reconnect error in the returned error", func() {
				conn.LookupDomainByNameErr = connLost
				conn.ReconnectErr = errors.New("still down")
				Expect(d.DestroyDomain("vm-1")).To(MatchError(ContainSubstring("still down")))
			})

			It("reports the reconnect error only once", func() {
				conn.LookupDomainByNameErr = connLost
				conn.ReconnectErr = errors.New("still down")
				err := d.DestroyDomain("vm-1")
				Expect(strings.Count(err.Error(), "reconnect failed")).To(Equal(1))
			})

			It("stops retrying when the connection cannot be re-opened", func() {
				conn.LookupDomainByNameErr = connLost
				conn.ReconnectErr = driver.ErrNoReconnectURI
				Expect(d.DestroyDomain("vm-1")).To(HaveOccurred())
				Expect(conn.ReconnectCalls).To(Equal(1))
			})

			It("does not reconnect for unrelated libvirt errors", func() {
				conn.LookupDomainByNameErr = libvirt.Error{Code: libvirt.ERR_OPERATION_FAILED, Domain: libvirt.FROM_QEMU}
				Expect(d.DestroyDomain("vm-1")).To(HaveOccurred())
				Expect(conn.ReconnectCalls).To(Equal(0))
			})

			It("reconnects when shutting down a domain", func() {
				conn.LookupDomainByNameErr = connLost
				conn.OnReconnect = func() { conn.LookupDomainByNameErr = errors.New("gone") }
				Expect(d.ShutdownDomain("vm-1")).To(HaveOccurred())
				Expect(conn.ReconnectCalls).To(Equal(1))
			})

			It("reconnects when looking up a domain", func() {
				conn.LookupDomainByNameErr = connLost
				conn.OnReconnect = func() { conn.LookupDomainByNameErr = errors.New("gone") }
				_, err := d.LookupDomain("vm-1")
				Expect(err).To(HaveOccurred())
				Expect(conn.ReconnectCalls).To(Equal(1))
			})
		})
	})

	Describe("DeleteStorageVol", func() {
		It("returns nil when pool not found (idempotent)", func() {
			conn.LookupStoragePoolByNameErr = libvirt.Error{Code: libvirt.ERR_NO_STORAGE_POOL}
			Expect(d.DeleteStorageVol("default", "vol-1")).To(Succeed())
		})

		It("returns error for non-pool-not-found pool lookup failure", func() {
			conn.LookupStoragePoolByNameErr = errors.New("unexpected pool error")
			Expect(d.DeleteStorageVol("default", "vol-1")).To(HaveOccurred())
		})
	})

	Describe("StartDomain / ShutdownDomain / RebootDomain", func() {
		It("returns error when domain not found for Start", func() {
			conn.LookupDomainByNameErr = errors.New("not found")
			Expect(d.StartDomain("vm-1")).To(HaveOccurred())
		})

		It("returns error when domain not found for Shutdown", func() {
			conn.LookupDomainByNameErr = errors.New("not found")
			Expect(d.ShutdownDomain("vm-1")).To(HaveOccurred())
		})

		It("returns error when domain not found for Reboot", func() {
			conn.LookupDomainByNameErr = errors.New("not found")
			Expect(d.RebootDomain("vm-1")).To(HaveOccurred())
		})

		It("returns error when lookup returns nil domain with no error", func() {
			// conn returns (nil, nil) by default - withDomain must guard against nil
			Expect(d.StartDomain("vm-1")).To(HaveOccurred())
		})

		It("returns error when lookup returns nil domain with no error for Shutdown", func() {
			// conn returns (nil, nil) by default - withDomain must guard against nil
			Expect(d.ShutdownDomain("vm-1")).To(HaveOccurred())
		})
	})

	Describe("UpdateDomainMemory / UpdateDomainCPUs", func() {
		It("returns error when domain not found for UpdateDomainMemory", func() {
			conn.LookupDomainByNameErr = errors.New("not found")
			Expect(d.UpdateDomainMemory("vm-1", 512)).To(HaveOccurred())
		})

		It("returns error when domain not found for UpdateDomainCPUs", func() {
			conn.LookupDomainByNameErr = errors.New("not found")
			Expect(d.UpdateDomainCPUs("vm-1", 2)).To(HaveOccurred())
		})

		It("returns error when lookup returns nil domain with no error for UpdateDomainMemory", func() {
			Expect(d.UpdateDomainMemory("vm-1", 512)).To(HaveOccurred())
		})

		It("returns error when lookup returns nil domain with no error for UpdateDomainCPUs", func() {
			Expect(d.UpdateDomainCPUs("vm-1", 2)).To(HaveOccurred())
		})
	})

	Describe("AttachDevice / DetachDevice", func() {
		It("returns the lookup error from AttachDevice", func() {
			conn.LookupDomainByNameErr = errors.New("not found")
			Expect(d.AttachDevice("vm-1", "<disk/>")).To(MatchError("not found"))
		})

		It("returns the lookup error from DetachDevice so callers can detect a missing domain", func() {
			conn.LookupDomainByNameErr = libvirt.Error{Code: libvirt.ERR_NO_DOMAIN}
			err := d.DetachDevice("vm-1", "<disk/>")
			Expect(err).To(HaveOccurred())
			Expect(d.IsMissingDomainErr(err)).To(BeTrue())
		})

		It("returns error when lookup returns nil domain with no error", func() {
			Expect(d.AttachDevice("vm-1", "<disk/>")).To(HaveOccurred())
			Expect(d.DetachDevice("vm-1", "<disk/>")).To(HaveOccurred())
			_, err := d.DiskTargets("vm-1")
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("Host", func() {
		caps := func(arch, guests string) string {
			return "<capabilities><host><uuid>x</uuid><cpu><arch>" + arch + "</arch><model>m</model></cpu></host>" +
				guests + "</capabilities>"
		}
		guest := func(arch string, domains ...string) string {
			g := "<guest><os_type>hvm</os_type><arch name='" + arch + "'><wordsize>64</wordsize>"
			for _, d := range domains {
				g += "<domain type='" + d + "'/>"
			}
			return g + "</arch></guest>"
		}

		It("reports the libvirt host's CPU architecture", func() {
			for _, arch := range []string{"x86_64", "aarch64", "ppc64le"} {
				conn.GetCapabilitiesResult = caps(arch, "")
				host, err := d.Host()
				Expect(err).ToNot(HaveOccurred())
				Expect(host.Arch).To(Equal(arch))
			}
		})

		It("offers KVM only when libvirt has a kvm domain for the host's architecture", func() {
			both := []string{"aarch64", "x86_64"}
			conn.GetCapabilitiesResult = caps("aarch64", guest("aarch64", "qemu", "kvm")+guest("x86_64", "qemu"))
			Expect(d.Host()).To(Equal(driver.Host{Arch: "aarch64", KVM: true, GuestArches: both}))

			// An aarch64 cloud VM or CI runner without /dev/kvm.
			conn.GetCapabilitiesResult = caps("aarch64", guest("aarch64", "qemu")+guest("x86_64", "qemu"))
			Expect(d.Host()).To(Equal(driver.Host{Arch: "aarch64", GuestArches: both}))

			// KVM for another architecture doesn't count.
			conn.GetCapabilitiesResult = caps("aarch64", guest("x86_64", "kvm"))
			Expect(d.Host()).To(Equal(driver.Host{Arch: "aarch64", GuestArches: []string{"x86_64"}}))
		})

		It("lists the architectures libvirt has a QEMU emulator for, and the libvirt version", func() {
			lxc := "<guest><os_type>exe</os_type><arch name='aarch64'><domain type='lxc'/></arch></guest>"
			conn.GetCapabilitiesResult = caps("aarch64", guest("x86_64", "qemu")+lxc)
			conn.GetLibVersionResult = 10000000
			host, err := d.Host()
			Expect(err).ToNot(HaveOccurred())
			Expect(host.GuestArches).To(Equal([]string{"x86_64"}), "LXC (exe) guests aren't QEMU emulators")
			Expect(host.CanEmulate("aarch64")).To(BeFalse())
			Expect(host.LibvirtVersion).To(Equal(uint32(10000000)))
			Expect(host.LibvirtAtLeast(7, 1)).To(BeTrue())
		})

		It("reconnects when libvirtd dropped the connection", func() {
			conn.GetCapabilitiesErr = libvirt.Error{Code: libvirt.ERR_SYSTEM_ERROR, Domain: libvirt.FROM_RPC}
			conn.OnReconnect = func() {
				conn.GetCapabilitiesErr = nil
				conn.GetCapabilitiesResult = caps("x86_64", guest("x86_64", "kvm"))
			}
			Expect(d.Host()).To(Equal(driver.Host{Arch: "x86_64", KVM: true, GuestArches: []string{"x86_64"}}))
			Expect(conn.ReconnectCalls).To(Equal(1))
		})

		It("returns the capabilities error", func() {
			conn.GetCapabilitiesErr = errors.New("connection lost")
			_, err := d.Host()
			Expect(err).To(MatchError(ContainSubstring("connection lost")))
		})

		It("fails when the capabilities have no host arch", func() {
			conn.GetCapabilitiesResult = "<capabilities><host/></capabilities>"
			_, err := d.Host()
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("free PCIe root ports", func() {
		It("counts the root ports no device sits on", func() {
			xml := `<domain><devices>
  <disk><address type='pci' domain='0x0000' bus='0x01' slot='0x00' function='0x0'/></disk>
  <interface><address type='pci' domain='0x0000' bus='0x02' slot='0x00' function='0x0'/></interface>
  <controller type='pci' index='0' model='pcie-root'/>
  <controller type='pci' index='1' model='pcie-root-port'><address type='pci' bus='0x00' slot='0x01'/></controller>
  <controller type='pci' index='2' model='pcie-root-port'><address type='pci' bus='0x00' slot='0x02'/></controller>
  <controller type='pci' index='3' model='pcie-root-port'><address type='pci' bus='0x00' slot='0x03'/></controller>
  <controller type='pci' index='4' model='pcie-root-port'><address type='pci' bus='0x00' slot='0x04'/></controller>
</devices></domain>`
			Expect(driver.FreePCIeRootPorts(xml)).To(Equal(2))
		})

		It("has no root-port limit on a machine without root ports", func() {
			Expect(driver.FreePCIeRootPorts(`<domain><devices><disk><address type='pci' bus='0x00' slot='0x04'/></disk></devices></domain>`)).To(Equal(-1))
		})
	})

	Describe("CreateStorageVol", func() {
		It("returns error when pool not found", func() {
			conn.LookupStoragePoolByNameErr = errors.New("pool not found")
			_, err := d.CreateStorageVol("default", "vol-1", 100)
			Expect(err).To(HaveOccurred())
		})
	})
})
