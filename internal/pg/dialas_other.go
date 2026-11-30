//go:build !(linux && (amd64 || arm64))

package pg

import (
	"context"
	"net"
)

// dialSocket connects to a Unix socket as the current user.
func dialSocket(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), addr string) (net.Conn, error) {
	return dial(ctx, "unix", addr)
}
