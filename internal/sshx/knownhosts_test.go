package sshx

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// testKey is a host key as known_hosts lines carry one; forgetting a
// host never reads it.
const testKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"

func writeKnownHosts(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "known_hosts")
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

// hashedEntry is name's known_hosts host field as OpenSSH hashes it.
func hashedEntry(name string) string {
	salt := []byte("0123456789abcdefghij")
	mac := hmac.New(sha1.New, salt)
	mac.Write([]byte(name))
	return "|1|" + base64.StdEncoding.EncodeToString(salt) + "|" +
		base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func TestKnownHostsName(t *testing.T) {
	for _, c := range []struct {
		addr string
		port int
		want string
	}{
		{"192.168.1.1", 22, "192.168.1.1"},
		{"192.168.1.1", 2222, "[192.168.1.1]:2222"},
		{"example.com", 22, "example.com"},
		{"example.com", 2200, "[example.com]:2200"},
		{"::1", 22, "::1"},
		{"::1", 2222, "[::1]:2222"},
	} {
		if got := KnownHostsName(c.addr, c.port); got != c.want {
			t.Errorf("KnownHostsName(%q, %d) = %q, want %q", c.addr, c.port, got, c.want)
		}
	}
}

func TestForgetHostKeyPlain(t *testing.T) {
	path := writeKnownHosts(t,
		"192.168.1.1 "+testKey+"\n"+
			"other.example.com "+testKey+"\n")
	removed, err := ForgetHostKey(path, "192.168.1.1")
	if err != nil || removed != 1 {
		t.Fatalf("removed %d, err %v", removed, err)
	}
	if got, want := readKnownHosts(t, path), "other.example.com "+testKey+"\n"; got != want {
		t.Errorf("file %q, want %q", got, want)
	}
}

func TestForgetHostKeyPort(t *testing.T) {
	path := writeKnownHosts(t,
		"192.168.1.1 "+testKey+"\n"+
			"[192.168.1.1]:2222 "+testKey+"\n")
	removed, err := ForgetHostKey(path, KnownHostsName("192.168.1.1", 2222))
	if err != nil || removed != 1 {
		t.Fatalf("removed %d, err %v", removed, err)
	}
	if got, want := readKnownHosts(t, path), "192.168.1.1 "+testKey+"\n"; got != want {
		t.Errorf("file %q, want %q", got, want)
	}
}

func TestForgetHostKeyCommaList(t *testing.T) {
	path := writeKnownHosts(t,
		"a.example.com,b.example.com,c.example.com "+testKey+" a comment\n"+
			"b.example.com,d.example.com "+testKey+"\n")
	removed, err := ForgetHostKey(path, "b.example.com")
	if err != nil || removed != 2 {
		t.Fatalf("removed %d, err %v", removed, err)
	}
	want := "a.example.com,c.example.com " + testKey + " a comment\n" +
		"d.example.com " + testKey + "\n"
	if got := readKnownHosts(t, path); got != want {
		t.Errorf("file %q, want %q", got, want)
	}
}

func TestForgetHostKeyHashed(t *testing.T) {
	path := writeKnownHosts(t,
		hashedEntry("192.168.1.1")+" "+testKey+"\n"+
			hashedEntry("other.example.com")+" "+testKey+"\n"+
			"plain.example.com "+testKey+"\n")
	removed, err := ForgetHostKey(path, "192.168.1.1")
	if err != nil || removed != 1 {
		t.Fatalf("removed %d, err %v", removed, err)
	}
	want := hashedEntry("other.example.com") + " " + testKey + "\n" +
		"plain.example.com " + testKey + "\n"
	if got := readKnownHosts(t, path); got != want {
		t.Errorf("file %q, want %q", got, want)
	}
	// A host with no hashed entry forgets nothing.
	removed, err = ForgetHostKey(path, "missing.example.com")
	if err != nil || removed != 0 {
		t.Fatalf("removed %d, err %v", removed, err)
	}
	if got := readKnownHosts(t, path); got != want {
		t.Errorf("file changed to %q", got)
	}
}

func TestForgetHostKeyKeepsTheRest(t *testing.T) {
	content := "# a comment\n" +
		"\n" +
		"@cert-authority *.example.com " + testKey + "\n" +
		"@revoked bad.example.com " + testKey + "\n" +
		"192.168.1.1 " + testKey + "\n" +
		"*.example.com " + testKey + "\n" +
		"other.example.com " + testKey + " trailing comment" // no final newline
	path := writeKnownHosts(t, content)
	removed, err := ForgetHostKey(path, "192.168.1.1")
	if err != nil || removed != 1 {
		t.Fatalf("removed %d, err %v", removed, err)
	}
	want := "# a comment\n" +
		"\n" +
		"@cert-authority *.example.com " + testKey + "\n" +
		"@revoked bad.example.com " + testKey + "\n" +
		"*.example.com " + testKey + "\n" +
		"other.example.com " + testKey + " trailing comment"
	if got := readKnownHosts(t, path); got != want {
		t.Errorf("file %q, want %q", got, want)
	}
}

func TestForgetHostKeyMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "known_hosts")
	removed, err := ForgetHostKey(path, "192.168.1.1")
	if err != nil || removed != 0 {
		t.Fatalf("removed %d, err %v", removed, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("file created: %v", err)
	}
}

func TestForgetHostKeyNoMatchLeavesFile(t *testing.T) {
	content := "other.example.com " + testKey + "\n"
	path := writeKnownHosts(t, content)
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.Local)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	removed, err := ForgetHostKey(path, "192.168.1.1")
	if err != nil || removed != 0 {
		t.Fatalf("removed %d, err %v", removed, err)
	}
	if got := readKnownHosts(t, path); got != content {
		t.Errorf("file %q, want %q", got, content)
	}
	if info, err := os.Stat(path); err != nil || !info.ModTime().Equal(old) {
		t.Errorf("file rewritten: %v %v", info, err)
	}
}

func TestForgetHostKeyDefaultPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FINALLYSHELL_DIR", dir)
	path := filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(path, []byte("192.168.1.1 "+testKey+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	removed, err := ForgetHostKey("", "192.168.1.1")
	if err != nil || removed != 1 {
		t.Fatalf("removed %d, err %v", removed, err)
	}
	if got := readKnownHosts(t, path); got != "" {
		t.Errorf("file %q, want empty", got)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, err %v", info, err)
	}
}
