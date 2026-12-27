package main

import (
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"

	boshlog "github.com/cloudfoundry/bosh-utils/logger"
	"golang.org/x/crypto/ssh"
)

const libvirtSockPath = "/var/run/libvirt/libvirt-sock"

// remoteLibvirt returns the socket of the daemon serving backendURI on a host
// where the SSH user has uid, and the URI that reaches it through localSock.
// VirtualBox machines belong to a user, so a vbox:///session URI means that
// user's virtvboxd rather than the system daemon.
func remoteLibvirt(backendURI, uid, localSock string) (socket, uri string) {
	u, err := url.Parse(backendURI)
	if err != nil {
		u = &url.URL{} // rejected by FactoryOpts.Validate
	}
	scheme, _, _ := strings.Cut(u.Scheme, "+")

	socket, path := libvirtSockPath, "/system"
	if scheme == "vbox" && u.Path == "/session" {
		socket, path = "/run/user/"+uid+"/libvirt/virtvboxd-sock", u.Path
	}
	return socket, fmt.Sprintf("%s+unix://%s?socket=%s", scheme, path, localSock)
}

// remoteUID returns the numeric ID of the SSH user.
func remoteUID(client *ssh.Client) (string, error) {
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close() //nolint:errcheck

	out, err := session.Output("id -u")
	return strings.TrimSpace(string(out)), err
}

// sshLibvirtURI establishes an SSH connection to host, forwards the remote
// libvirt Unix socket to a local temp socket, and returns the local
// libvirt URI (e.g. "qemu+unix:///system?socket=/tmp/lv-<pid>.sock") plus
// a cleanup function that tears down the listener and SSH connection.
//
// When host is empty it returns ("", noop, nil) so the caller can always
// use the return value without branching.
func sshLibvirtURI(
	backendURI, host string, port int,
	username, privateKeyPEM, hostKeyLine string,
	logger boshlog.Logger,
) (uri string, cleanup func(), err error) {
	cleanup = func() {}
	if host == "" {
		return "", cleanup, nil
	}

	pubKey, _, _, _, err := ssh.ParseAuthorizedKey([]byte(hostKeyLine))
	if err != nil {
		return "", cleanup, fmt.Errorf("parsing host key: %w", err)
	}
	keySigner, err := ssh.ParsePrivateKey([]byte(privateKeyPEM))
	if err != nil {
		return "", cleanup, fmt.Errorf("parsing private key: %w", err)
	}

	sshPort := port
	if sshPort <= 0 {
		sshPort = 22
	}

	clientCfg := &ssh.ClientConfig{
		User:              username,
		Auth:              []ssh.AuthMethod{ssh.PublicKeys(keySigner)},
		HostKeyCallback:   ssh.FixedHostKey(pubKey),
		HostKeyAlgorithms: []string{pubKey.Type()},
	}
	sshClient, err := ssh.Dial("tcp", fmt.Sprintf("%s:%d", host, sshPort), clientCfg)
	if err != nil {
		return "", cleanup, fmt.Errorf("SSH dial %s:%d: %w", host, sshPort, err)
	}

	uid, err := remoteUID(sshClient)
	if err != nil {
		_ = sshClient.Close()
		return "", cleanup, fmt.Errorf("reading the SSH user's ID: %w", err)
	}

	tmpSock := fmt.Sprintf("/tmp/libvirt-cpi-%d.sock", os.Getpid())
	_ = os.Remove(tmpSock) // remove stale socket from previous run
	ln, err := net.Listen("unix", tmpSock)
	if err != nil {
		_ = sshClient.Close()
		return "", cleanup, fmt.Errorf("listen unix %s: %w", tmpSock, err)
	}

	cleanup = func() {
		_ = ln.Close()
		_ = sshClient.Close()
		_ = os.Remove(tmpSock)
	}

	socket, localURI := remoteLibvirt(backendURI, uid, tmpSock)
	go serveTunnel(ln, sshClient, socket, logger)

	return localURI, cleanup, nil
}

// serveTunnel accepts connections on ln and bridges each one to the remote
// libvirt Unix socket via the SSH client.
func serveTunnel(ln net.Listener, sshClient *ssh.Client, socket string, logger boshlog.Logger) {
	for {
		local, err := ln.Accept()
		if err != nil {
			// listener closed - normal shutdown
			return
		}
		remote, err := sshClient.Dial("unix", socket)
		if err != nil {
			logger.Error("libvirt-ssh-tunnel", "Dial remote socket: %s", err)
			_ = local.Close()
			continue
		}
		go bridge(local, remote)
	}
}

// bridge copies data bidirectionally between two net.Conns, closing both when done.
func bridge(a, b net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	copyHalf := func(dst, src net.Conn) {
		defer wg.Done()
		_, _ = io.Copy(dst, src)
		// Signal EOF to the other side by closing the write half if possible.
		if hc, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = hc.CloseWrite()
		} else {
			_ = dst.Close()
		}
	}
	go copyHalf(a, b)
	go copyHalf(b, a)
	wg.Wait()
	_ = a.Close()
	_ = b.Close()
}
