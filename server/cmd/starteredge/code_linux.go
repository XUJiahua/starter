//go:build linux

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edge"
	"golang.org/x/sys/unix"
)

var errCodeInput = errors.New("registration input cancelled, unavailable or invalid; no request was sent")

func readCode(parent context.Context, instance, origin string, pipe bool) (code []byte, err error) {
	ctx, stop := signal.NotifyContext(parent, syscall.SIGHUP, syscall.SIGQUIT, syscall.SIGTSTP)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if pipe {
		info, e := os.Stdin.Stat()
		if e != nil || info.Mode()&(os.ModeNamedPipe|os.ModeSocket) == 0 {
			return nil, errCodeInput
		}
		return readLine(ctx, os.Stdin, false)
	}
	tty, e := os.OpenFile("/dev/tty", os.O_RDWR|syscall.O_NOCTTY, 0)
	if e != nil {
		return nil, errCodeInput
	}
	defer tty.Close()
	fd := int(tty.Fd())
	original, e := unix.IoctlGetTermios(fd, unix.TCGETS)
	if e != nil {
		return nil, errCodeInput
	}
	private := *original
	private.Lflag &^= unix.ECHO | unix.ECHONL
	private.Lflag |= unix.ICANON | unix.ISIG
	if unix.IoctlSetTermios(fd, unix.TCSETSF, &private) != nil {
		return nil, errCodeInput
	}
	defer func() {
		if unix.IoctlSetTermios(fd, unix.TCSETSF, original) != nil {
			clear(code)
			code = nil
			err = errCodeInput
		}
		fmt.Fprintln(tty)
	}()
	if _, e = fmt.Fprintf(tty, "Agent %s · %s\n请粘贴一次性注册码并回车（输入隐藏） / Input hidden. Registration code: ", instance, origin); e != nil {
		return nil, errCodeInput
	}
	return readLine(ctx, tty, true)
}

// Poll the descriptor in the calling goroutine. A cancellation cannot leave
// a reader waiting for the next shell command after restoring terminal echo.
func readLine(ctx context.Context, f *os.File, terminal bool) ([]byte, error) {
	var buf [edge.MaxCodeBytes + 3]byte
	defer clear(buf[:])
	fd := int(f.Fd())
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	n := 0
	for ctx.Err() == nil && n < len(buf) {
		ready, err := unix.Poll(poll, 100)
		if errors.Is(err, unix.EINTR) || ready == 0 && err == nil {
			continue
		}
		if err != nil || ctx.Err() != nil {
			return nil, errCodeInput
		}
		count, err := unix.Read(fd, buf[n:])
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return nil, errCodeInput
		}
		n += count
		if count == 0 || terminal && bytes.IndexByte(buf[:n], '\n') >= 0 {
			if terminal && (n == 0 || buf[n-1] != '\n') {
				return nil, errCodeInput
			}
			line := bytes.TrimSuffix(buf[:n], []byte("\n"))
			line = bytes.TrimSuffix(line, []byte("\r"))
			if len(line) == 0 || len(line) > edge.MaxCodeBytes || bytes.ContainsAny(line, "\r\n") {
				return nil, errCodeInput
			}
			return bytes.Clone(line), nil
		}
	}
	return nil, errCodeInput
}
