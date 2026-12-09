package app

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/internal/sshx"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// writeKnownHosts puts content in the config dir's known_hosts, where
// the app keeps it, and returns its path.
func writeKnownHosts(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(config.Dir(), "known_hosts")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readKnownHosts(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// A changed host key's banner offers to forget the old record and
// connect again: the entry goes, and the session dials afresh (and
// fails here, as nothing listens where the host points).
func TestHostKeyChangedBannerForget(t *testing.T) {
	a, p := testApp(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close() // nothing listens: the reconnect is refused at once

	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	name := sshx.KnownHostsName("127.0.0.1", port)
	other := "other.example.com " + key + "\n"
	path := writeKnownHosts(t, name+" "+key+"\n"+other)

	h := &config.Host{ID: config.NewHostID(), Name: "router", Addr: "127.0.0.1", Port: port, User: "root", Auth: config.AuthPassword}
	a.hosts.Add(h)
	a.passwords[h.ID] = "secret"
	s := newSession(h)
	s.status = statusFailed
	s.err = &sshx.HostKeyChangedError{Host: name, Fingerprint: "SHA256:abc", File: path}
	a.sessions = append(a.sessions, s)
	a.active = 0

	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	tt.Frame()
	if !tt.HasText(locales.ForgetOldKeyAndReconnect()) {
		t.Fatalf("no forget button; texts %q", tt.Texts())
	}
	if !tt.HasText(locales.ErrHostKeyChanged("SHA256:abc")) {
		t.Errorf("no changed-key banner; texts %q", tt.Texts())
	}
	if err := tt.Click(locales.ForgetOldKeyAndReconnect()); err != nil {
		t.Fatal(err)
	}
	if got := readKnownHosts(t, path); got != other {
		t.Errorf("known_hosts %q, want only the other host", got)
	}
	// The reconnect dials again and is refused: the failure it ends in
	// is the refused dial, not the changed key.
	p.until(t, "the reconnect to fail", func() bool {
		return s.status == statusFailed && s.err != nil
	})
	var changed *sshx.HostKeyChangedError
	if errors.As(s.err, &changed) {
		t.Errorf("still the changed key: %v", s.err)
	}
}

// The manager's host menu forgets a host's recorded key and says so
// under the tree; forgetting again says there is none.
func TestManagerForgetHostKey(t *testing.T) {
	_, _, tt := openTestManager(t)
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	other := "[203.0.113.11]:2222 " + key + "\n"               // web-2, on its port
	path := writeKnownHosts(t, "203.0.113.10 "+key+"\n"+other) // web-1

	rowMenu(t, tt, "web-1", locales.ForgetHostKey())
	if got := readKnownHosts(t, path); got != other {
		t.Errorf("known_hosts %q, want only web-2", got)
	}
	if !tt.HasText(locales.HostKeyForgotten("203.0.113.10")) {
		t.Errorf("no forgotten notice; texts %q", tt.Texts())
	}

	rowMenu(t, tt, "web-1", locales.ForgetHostKey())
	if !tt.HasText(locales.NoHostKeyRecorded("203.0.113.10")) {
		t.Errorf("no no-record notice; texts %q", tt.Texts())
	}
	if got := readKnownHosts(t, path); got != other || strings.Contains(got, "203.0.113.10 ") {
		t.Errorf("known_hosts %q changed", got)
	}
}
