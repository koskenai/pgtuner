//go:build linux && (amd64 || arm64)

package pg

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
)

// oPath is O_PATH of Linux on amd64 and arm64. The syscall package does not define it.
const oPath = 0x200000

// dialSocket connects to a Unix socket. When pgtuner runs as root and a different user owns the
// socket, only the connect call runs with the user and group of that owner. This is the same as
// "sudo -u postgres psql": a server with peer authentication for local connections then accepts
// the postgres user. A server with trust authentication accepts the connection as before.
//
// The user changes only for one locked thread, and only for the connect call. The thread changes
// back to root after the call. If it cannot change back, the thread stops with its goroutine.
func dialSocket(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), addr string) (net.Conn, error) {
	if os.Geteuid() != 0 {
		return dial(ctx, "unix", addr)
	}
	var st syscall.Stat_t
	if err := syscall.Stat(addr, &st); err != nil || st.Uid == 0 {
		return dial(ctx, "unix", addr)
	}
	// Root opens the directory of the socket. The connect call then uses /proc/self/fd, so the
	// other user does not need access to the path before the directory, for example /proc/PID/root
	// of a container.
	dir, err := syscall.Open(filepath.Dir(addr), oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return dial(ctx, "unix", addr)
	}
	defer syscall.Close(dir)
	path := "/proc/self/fd/" + strconv.Itoa(dir) + "/" + filepath.Base(addr)
	type result struct {
		c   net.Conn
		err error
	}
	ch := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		if _, _, e := syscall.RawSyscall(syscall.SYS_SETRESGID, ^uintptr(0), uintptr(st.Gid), ^uintptr(0)); e != 0 {
			runtime.UnlockOSThread()
			c, err := dial(ctx, "unix", addr)
			ch <- result{c, err}
			return
		}
		if _, _, e := syscall.RawSyscall(syscall.SYS_SETRESUID, ^uintptr(0), uintptr(st.Uid), ^uintptr(0)); e != 0 {
			if _, _, e := syscall.RawSyscall(syscall.SYS_SETRESGID, ^uintptr(0), 0, ^uintptr(0)); e == 0 {
				runtime.UnlockOSThread()
			}
			c, err := dial(ctx, "unix", addr)
			ch <- result{c, err}
			return
		}
		c, err := dial(ctx, "unix", path)
		_, _, e1 := syscall.RawSyscall(syscall.SYS_SETRESUID, ^uintptr(0), 0, ^uintptr(0))
		_, _, e2 := syscall.RawSyscall(syscall.SYS_SETRESGID, ^uintptr(0), 0, ^uintptr(0))
		if e1 == 0 && e2 == 0 {
			runtime.UnlockOSThread()
		}
		ch <- result{c, err}
	}()
	r := <-ch
	return r.c, r.err
}
