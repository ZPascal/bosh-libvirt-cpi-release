package main_test

import (
	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	main "bosh-libvirt-cpi/main"
)

var _ = Describe("the libvirt daemon reached over SSH", func() {
	It("is the system daemon for system URIs", func() {
		socket, uri := main.RemoteLibvirtForTest("qemu:///system", "1000", "/tmp/lv.sock")
		Expect(socket).To(Equal("/var/run/libvirt/libvirt-sock"))
		Expect(uri).To(Equal("qemu+unix:///system?socket=/tmp/lv.sock"))
	})

	It("keeps LXC on the system daemon", func() {
		socket, uri := main.RemoteLibvirtForTest("lxc:///", "1000", "/tmp/lv.sock")
		Expect(socket).To(Equal("/var/run/libvirt/libvirt-sock"))
		Expect(uri).To(Equal("lxc+unix:///system?socket=/tmp/lv.sock"))
	})

	It("is the user's VirtualBox daemon for vbox session URIs", func() {
		socket, uri := main.RemoteLibvirtForTest("vbox:///session", "1000", "/tmp/lv.sock")
		Expect(socket).To(Equal("/run/user/1000/libvirt/virtvboxd-sock"))
		Expect(uri).To(Equal("vbox+unix:///session?socket=/tmp/lv.sock"))
	})
})
