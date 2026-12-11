package cores

import (
	"context"
	"crypto/subtle"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// SSHOverlay turns a raw TCP endpoint (for example the local DNSTT forwarder)
// into an independently authenticated loopback SOCKS5 endpoint.
type SSHOverlay struct {
	listener net.Listener
	client   *ssh.Client
	username string
	password string
	done       chan struct{}
	once       sync.Once
	handlerMu  sync.Mutex
	stopping   bool
	conns      map[net.Conn]struct{}
	handlers   sync.WaitGroup
}

func (s *SSHOverlay) SocksAddress() string { return s.listener.Addr().String() }
func (s *SSHOverlay) Username() string     { return s.username }
func (s *SSHOverlay) Password() string     { return s.password }

func (s *SSHOverlay) Stop() {
	if s == nil { return }
	s.once.Do(func() {
		s.handlerMu.Lock()
		s.stopping = true
		for conn := range s.conns { _ = conn.Close() }
		s.handlerMu.Unlock()
		if s.listener != nil { _ = s.listener.Close() }
		if s.client != nil { _ = s.client.Close() }
		if s.done != nil { <-s.done }
		s.handlers.Wait()
	})
}

func pinnedSSHHostKeyCallback(pin string) (ssh.HostKeyCallback, error) {
	pin = strings.TrimSpace(pin)
	if pin == "" { return nil, fmt.Errorf("SSH host-key pin is required") }
	if strings.HasPrefix(pin, "SHA256:") {
		return func(_ string, _ net.Addr, key ssh.PublicKey) error {
			got := ssh.FingerprintSHA256(key)
			if subtle.ConstantTimeCompare([]byte(got), []byte(pin)) != 1 {
				return fmt.Errorf("SSH host-key fingerprint mismatch")
			}
			return nil
		}, nil
	}
	pinned, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(pin))
	if err != nil { return nil, fmt.Errorf("SSH host-key pin must be an authorized_keys public key or SHA256 fingerprint: %w", err) }
	if len(options) != 0 || strings.TrimSpace(string(rest)) != "" {
		return nil, fmt.Errorf("SSH host-key pin must contain exactly one public-key line without options")
	}
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		if subtle.ConstantTimeCompare(pinned.Marshal(), key.Marshal()) != 1 {
			return fmt.Errorf("SSH host key does not match pinned public key")
		}
		return nil
	}, nil
}

func startSSHOverlay(ctx context.Context, transportAddr string, params map[string]string, credentials SSHCredentials) (*SSHOverlay, error) {
	host := strings.TrimSpace(params["ssh_host"])
	if host == "" { return nil, fmt.Errorf("SSH overlay requires ssh_host") }
	port := 22
	if raw := strings.TrimSpace(params["ssh_port"]); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 65535 { return nil, fmt.Errorf("SSH overlay ssh_port must be 1..65535") }
		port = n
	}
	user := strings.TrimSpace(params["ssh_user"])
	if user == "" { return nil, fmt.Errorf("SSH overlay requires ssh_user") }
	hostKeyCallback, err := pinnedSSHHostKeyCallback(params["ssh_host_key"])
	if err != nil { return nil, err }

	password := credentials.Password
	privateKey := credentials.PrivateKey
	if (password == "") == (len(privateKey) == 0) {
		return nil, fmt.Errorf("SSH credential provider must return exactly one password or private key")
	}
	auth := make([]ssh.AuthMethod, 0, 1)
	if password != "" {
		auth = append(auth, ssh.Password(password))
	} else {
		signer, parseErr := ssh.ParsePrivateKey(privateKey)
		// The provider hands this short-lived byte slice to the SSH parser;
		// clear our copy immediately after parsing, including on failure.
		for i := range privateKey {
			privateKey[i] = 0
		}
		if parseErr != nil { return nil, fmt.Errorf("invalid SSH private key: %w", parseErr) }
		auth = append(auth, ssh.PublicKeys(signer))
	}
	cfg := &ssh.ClientConfig{User: user, Auth: auth, HostKeyCallback: hostKeyCallback, Timeout: 12 * time.Second}

	dialer := net.Dialer{Timeout: 12 * time.Second}
	raw, err := dialer.DialContext(ctx, "tcp", transportAddr)
	if err != nil { return nil, fmt.Errorf("connect SSH through DNS forwarder: %w", err) }
	_ = raw.SetDeadline(time.Now().Add(12 * time.Second))
	sshConn, chans, reqs, err := ssh.NewClientConn(raw, net.JoinHostPort(host, strconv.Itoa(port)), cfg)
	if err != nil { _ = raw.Close(); return nil, fmt.Errorf("SSH handshake or host-key verification failed: %w", err) }
	_ = raw.SetDeadline(time.Time{})
	client := ssh.NewClient(sshConn, chans, reqs)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil { _ = client.Close(); return nil, err }
	overlay := &SSHOverlay{listener: ln, client: client, username: RandomCredential(), password: RandomCredential(), done: make(chan struct{}), conns: make(map[net.Conn]struct{})}
	go overlay.serve()
	// A dead DNS transport closes the SSH session; stop accepting local SOCKS
	// clients as soon as the SSH transport itself terminates.
	go func() { _ = client.Wait(); overlay.Stop() }()
	return overlay, nil
}

func (s *SSHOverlay) serve() {
	defer close(s.done)
	for {
		conn, err := s.listener.Accept()
		if err != nil { return }
		s.handlerMu.Lock()
		if s.stopping {
			s.handlerMu.Unlock()
			_ = conn.Close()
			continue
		}
		s.handlers.Add(1)
		s.conns[conn] = struct{}{}
		s.handlerMu.Unlock()
		go func() {
			defer s.handlers.Done()
			defer func() { s.handlerMu.Lock(); delete(s.conns, conn); s.handlerMu.Unlock() }()
			s.handleSOCKS(conn)
		}()
	}
}

func (s *SSHOverlay) handleSOCKS(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	var greeting [2]byte
	if _, err := io.ReadFull(conn, greeting[:]); err != nil || greeting[0] != 5 || greeting[1] == 0 { return }
	methods := make([]byte, int(greeting[1]))
	if _, err := io.ReadFull(conn, methods); err != nil { return }
	hasAuth := false
	for _, m := range methods { if m == 2 { hasAuth = true } }
	if !hasAuth { _, _ = conn.Write([]byte{5, 0xff}); return }
	if _, err := conn.Write([]byte{5, 2}); err != nil { return }

	var authHead [2]byte
	if _, err := io.ReadFull(conn, authHead[:]); err != nil || authHead[0] != 1 { return }
	u := make([]byte, int(authHead[1]))
	if _, err := io.ReadFull(conn, u); err != nil { return }
	var passLen [1]byte
	if _, err := io.ReadFull(conn, passLen[:]); err != nil { return }
	p := make([]byte, int(passLen[0]))
	if _, err := io.ReadFull(conn, p); err != nil { return }
	ok := subtle.ConstantTimeCompare(u, []byte(s.username)) & subtle.ConstantTimeCompare(p, []byte(s.password))
	if ok != 1 { _, _ = conn.Write([]byte{1, 1}); return }
	if _, err := conn.Write([]byte{1, 0}); err != nil { return }

	var head [4]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil || head[0] != 5 { return }
	if head[1] != 1 { _, _ = conn.Write([]byte{5, 7, 0, 1, 0, 0, 0, 0, 0, 0}); return }
	var host string
	switch head[3] {
	case 1:
		b := make([]byte, 4); if _, err := io.ReadFull(conn, b); err != nil { return }; host = net.IP(b).String()
	case 4:
		b := make([]byte, 16); if _, err := io.ReadFull(conn, b); err != nil { return }; host = net.IP(b).String()
	case 3:
		var n [1]byte; if _, err := io.ReadFull(conn, n[:]); err != nil { return }
		b := make([]byte, int(n[0])); if _, err := io.ReadFull(conn, b); err != nil { return }; host = string(b)
	default:
		_, _ = conn.Write([]byte{5, 8, 0, 1, 0, 0, 0, 0, 0, 0}); return
	}
	var portBytes [2]byte
	if _, err := io.ReadFull(conn, portBytes[:]); err != nil { return }
	target := net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(portBytes[:]))))
	upstream, err := s.client.Dial("tcp", target)
	if err != nil { _, _ = conn.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0}); return }
	defer upstream.Close()
	_ = conn.SetDeadline(time.Time{})
	if _, err := conn.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil { return }
	done := make(chan struct{}, 1)
	go func() { _, _ = io.Copy(upstream, conn); _ = upstream.Close(); done <- struct{}{} }()
	_, _ = io.Copy(conn, upstream)
	_ = conn.Close()
	<-done
}
