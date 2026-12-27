package testutil

import (
	"bytes"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// RunRegistrationTerminal exercises the human-facing /dev/tty path. Keep stdout
// separate so the native service test can validate its normal JSON receipt.
// Never include the terminal transcript or the private input in a failure.
func RunRegistrationTerminal(t *testing.T, cmd *exec.Cmd, instance, origin string, input []byte, forbidden ...string) ([]byte, error) {
	t.Helper()
	master, e := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if e != nil {
		t.Fatal("PTY unavailable")
	}
	defer master.Close()
	fd := int(master.Fd())
	n, e := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if e != nil || unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0) != nil {
		t.Fatal("PTY setup failed")
	}
	slave, e := os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|unix.O_NOCTTY, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer slave.Close()
	initial, e := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
	if e != nil || initial.Lflag&unix.ECHO == 0 {
		t.Fatal("PTY not initially echoing")
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	cmd.Stdin = slave
	var output, diagnostics bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &diagnostics
	if cmd.Start() != nil {
		t.Fatal("terminal child unavailable")
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	var text bytes.Buffer
	read := func(timeout int) bool {
		ready, e := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, timeout)
		if e != nil || ready != 1 {
			return false
		}
		b := make([]byte, 4096)
		count, e := unix.Read(fd, b)
		if e != nil || count < 1 {
			return false
		}
		text.Write(b[:count])
		return true
	}
	for text.Len() < 4096 && !strings.Contains(text.String(), "Registration code:") && read(10000) {
	}
	if !strings.Contains(text.String(), "Registration code:") ||
		!strings.Contains(text.String(), instance) || !strings.Contains(text.String(), origin) {
		t.Fatal("terminal identity prompt missing")
	}
	hidden, e := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
	if e != nil || hidden.Lflag&unix.ECHO != 0 {
		t.Fatal("code would echo")
	}

	if n, err := master.Write(input); err != nil || n != len(input) {
		t.Fatal("terminal input failed")
	}
	commandErr := cmd.Wait()
	for text.Len() < 8192 && read(0) {
	}
	restored, err := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
	if err != nil || restored.Lflag != initial.Lflag {
		t.Fatal("terminal state not restored")
	}
	if text.Len() >= 8192 {
		t.Fatal("unexpected registration transcript size")
	}
	for _, raw := range [][]byte{text.Bytes(), diagnostics.Bytes(), output.Bytes()} {
		if bytes.Contains(raw, []byte("se1.")) {
			t.Fatal("registration code echoed")
		}
		for _, value := range forbidden {
			if value != "" && bytes.Contains(raw, []byte(value)) {
				t.Fatal("terminal leaked registration material")
			}
		}
	}
	return output.Bytes(), commandErr
}
