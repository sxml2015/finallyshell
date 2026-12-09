package sshx

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"finallyshell/internal/config"

	"golang.org/x/crypto/ssh/knownhosts"
)

// defaultKnownHostsPath is the known_hosts file Options uses when it
// names none.
func defaultKnownHostsPath() string {
	return filepath.Join(config.Dir(), "known_hosts")
}

// KnownHostsName is the name a host's entry has in known_hosts: the
// normalized host:port the host key callback checks against, so port 22
// is the bare host and any other port is "[host]:port".
func KnownHostsName(addr string, port int) string {
	return knownhosts.Normalize(net.JoinHostPort(addr, strconv.Itoa(port)))
}

// ForgetHostKey removes every known_hosts entry for name, a normalized
// name from KnownHostsName or HostKeyChangedError.Host, from the file at
// path, the default known_hosts when path is empty. It reports how many
// entries it removed: a line dropped counts one, and so does a host
// taken out of a comma separated list. Hashed entries are matched by
// their HMAC, as OpenSSH writes them. Comments, blank lines, marker
// lines and every other entry are kept byte for byte, and a file with
// no matching entry, or no file at all, is left as it is.
func ForgetHostKey(path, name string) (int, error) {
	if path == "" {
		path = defaultKnownHostsPath()
	}
	knownHostsMu.Lock()
	defer knownHostsMu.Unlock()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	kept, removed := forgetHostKeyLines(string(data), name)
	if removed == 0 {
		return 0, nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".known_hosts-*")
	if err != nil {
		return 0, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // a no-op once the rename lands
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return 0, err
	}
	if _, err := tmp.WriteString(kept); err != nil {
		tmp.Close()
		return 0, err
	}
	if err := tmp.Close(); err != nil {
		return 0, err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return 0, err
	}
	return removed, nil
}

// forgetHostKeyLines is the file content with name's entries removed,
// and how many there were.
func forgetHostKeyLines(content, name string) (string, int) {
	var kept strings.Builder
	removed := 0
	for len(content) > 0 {
		line := content
		if i := strings.IndexByte(content, '\n'); i >= 0 {
			line, content = content[:i+1], content[i+1:]
		} else {
			content = ""
		}
		out, n := forgetHostKeyLine(line, name)
		kept.WriteString(out)
		removed += n
	}
	return kept.String(), removed
}

// forgetHostKeyLine is one line, terminator included, with name's entry
// removed from it: the line as it was when it holds no such entry, the
// line without name when other hosts share it, and "" when name was
// its only host.
func forgetHostKeyLine(line, name string) (string, int) {
	fields := strings.Fields(line)
	if len(fields) == 0 || strings.HasPrefix(fields[0], "#") || strings.HasPrefix(fields[0], "@") {
		return line, 0 // blank, a comment, or a marker line
	}
	hosts := fields[0]
	if strings.HasPrefix(hosts, "|") {
		if hashedHostMatches(hosts, name) {
			return "", 1
		}
		return line, 0
	}
	list := strings.Split(hosts, ",")
	kept := list[:0]
	removed := 0
	for _, host := range list {
		if host == name {
			removed++
		} else {
			kept = append(kept, host)
		}
	}
	if removed == 0 {
		return line, 0
	}
	if len(kept) == 0 {
		return "", removed
	}
	start := strings.Index(line, hosts)
	return line[:start] + strings.Join(kept, ",") + line[start+len(hosts):], removed
}

// hashedHostMatches says whether a hashed known_hosts host field,
// "|1|salt|hash" as OpenSSH writes it, is name's.
func hashedHostMatches(field, name string) bool {
	parts := strings.Split(field, "|")
	if len(parts) != 4 || parts[0] != "" || parts[1] != "1" {
		return false
	}
	salt, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := base64.StdEncoding.DecodeString(parts[3])
	if err != nil {
		return false
	}
	mac := hmac.New(sha1.New, salt)
	mac.Write([]byte(name))
	return hmac.Equal(mac.Sum(nil), want)
}
