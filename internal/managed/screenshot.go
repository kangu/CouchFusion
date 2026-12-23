//go:build linux || darwin

package managed

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const maxImageBytes = 10 << 20

func validScreenshot(data string) bool {
	kind, encoded, ok := strings.Cut(data, ",")
	if !ok || len(encoded) > base64.StdEncoding.EncodedLen(maxImageBytes) || strings.ContainsAny(encoded, "\n\r") {
		return false
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) > maxImageBytes {
		return false
	}
	switch kind {
	case "data:image/png;base64":
		return bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n"))
	case "data:image/jpeg;base64":
		return bytes.HasPrefix(raw, []byte("\xff\xd8\xff"))
	case "data:image/webp;base64":
		return len(raw) >= 12 && string(raw[:4]) == "RIFF" && string(raw[8:12]) == "WEBP"
	}
	return false
}

type screenshotHandoff struct {
	net.Listener
	uid uint32
}

func bindScreenshot(path, runner string) (*screenshotHandoff, error) {
	uid := uint32(os.Geteuid())
	if runner == "systemd" {
		account, err := user.Lookup("cfagent")
		if err != nil {
			return nil, err
		}
		n, err := strconv.ParseUint(account.Uid, 10, 32)
		if err != nil {
			return nil, err
		}
		uid = uint32(n)
	}
	ln, err := listenPrivate(path)
	if err != nil {
		return nil, err
	}
	// The two packaged accounts share cfsrc. Restrict socket access to that
	// group and independently verify the kernel-supplied UID on each accept.
	if runner == "systemd" {
		gid, err := sourceGroup()
		if err == nil {
			err = os.Chown(path, -1, gid)
		}
		if err == nil {
			err = os.Chmod(path, 0660)
		}
		if err != nil {
			ln.Close()
			return nil, err
		}
	}
	return &screenshotHandoff{Listener: ln, uid: uid}, nil
}

func (h *screenshotHandoff) accepts(c *net.UnixConn) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	ok := false
	err = raw.Control(func(fd uintptr) {
		actual, err := socketUID(int(fd))
		ok = err == nil && actual == h.uid
	})
	return err == nil && ok
}

func (h *screenshotHandoff) send(parent context.Context, image string) error {
	defer h.Close()
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { h.Close() })
	defer stop()
	for {
		conn, err := h.Accept()
		if err != nil {
			return err
		}
		if c, ok := conn.(*net.UnixConn); !ok || !h.accepts(c) {
			conn.Close()
			continue
		}
		defer conn.Close()
		cancelWrite := context.AfterFunc(ctx, func() { conn.Close() })
		defer cancelWrite()
		_, err = io.WriteString(conn, image)
		return err
	}
}

func readScreenshot(ctx context.Context, specDir, id string) (string, error) {
	dir, cleanup, err := shortSocketDir(specDir)
	if err != nil {
		return "", err
	}
	defer cleanup()
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "unix", filepath.Join(dir, id+".sock"))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	var data strings.Builder
	if _, err = io.Copy(&data, io.LimitReader(conn, (15<<20)+1)); err != nil || !validScreenshot(data.String()) {
		return "", errors.New("invalid screenshot data")
	}
	return data.String(), nil
}
