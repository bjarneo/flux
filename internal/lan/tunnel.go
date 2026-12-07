package lan

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"
	"time"

	"flux/internal/proto"
)

// A tunnel turns a payload socket around. Without a tunnel, the sender of
// a payload listens and the receiver connects in, which a firewall on this
// computer blocks. With a tunnel, the phone listens, sends
// its port in a flux.tunnel packet, and fluxd connects out. The listener is
// the TLS server, and fluxd is the TLS client.

// tunnelWait is how long fluxd waits for the flux.tunnel packet.
const tunnelWait = 30 * time.Second

type tunnelReply struct {
	port int
	err  string
}

type tunnels struct {
	mu      sync.Mutex
	waiting map[string]chan tunnelReply
}

// CanTunnel reports whether the peer opens tunnel listeners. A peer that
// sends flux.tunnel packets lists the type in its outgoing capabilities.
func (l *Link) CanTunnel() bool {
	return slices.Contains(l.Identity.OutgoingCapabilities, proto.TypeFluxTunnel)
}

// TunnelReady passes the body of a flux.tunnel packet to the call that
// waits for it. A fast peer can answer before OpenTunnel waits, so the
// reply stays in the channel until OpenTunnel reads it. A second reply for
// the same tunnel is dropped.
func (l *Link) TunnelReady(id string, port int, errMsg string) {
	l.tun.mu.Lock()
	ch := l.tun.waiting[id]
	l.tun.mu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- tunnelReply{port: port, err: errMsg}:
	default:
	}
}

// CancelTunnel removes tunnel id. Call it when the packet that names the
// tunnel was not sent.
func (l *Link) CancelTunnel(id string) {
	l.tun.mu.Lock()
	delete(l.tun.waiting, id)
	l.tun.mu.Unlock()
}

// NewTunnelID returns a token for a tunnel and registers it. Call
// OpenTunnel with the token after the packet that names it is sent, or
// CancelTunnel when the send fails.
func (l *Link) NewTunnelID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	l.tun.mu.Lock()
	if l.tun.waiting == nil {
		l.tun.waiting = map[string]chan tunnelReply{}
	}
	l.tun.waiting[id] = make(chan tunnelReply, 1)
	l.tun.mu.Unlock()
	return id
}

// OpenTunnel waits for the port of tunnel id and connects to it. It returns
// the TLS connection after it checks the pinned certificate.
func (l *Link) OpenTunnel(ctx context.Context, id string) (*tls.Conn, error) {
	l.tun.mu.Lock()
	ch := l.tun.waiting[id]
	l.tun.mu.Unlock()
	if ch == nil {
		return nil, fmt.Errorf("no tunnel %s", id)
	}
	defer l.CancelTunnel(id)
	var reply tunnelReply
	select {
	case reply = <-ch:
	case <-time.After(tunnelWait):
		return nil, errors.New("the device did not open a tunnel within 30 seconds")
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-l.done:
		return nil, net.ErrClosed
	}
	if reply.err != "" {
		return nil, fmt.Errorf("the device could not open a tunnel: %s", reply.err)
	}
	return l.DialPeer(ctx, reply.port)
}

// DialPeer connects to a TLS listener that the peer opened on a port from
// MinPayloadPort to MaxPayloadPort, as the TLS client. It checks the pinned
// certificate.
func (l *Link) DialPeer(ctx context.Context, port int) (*tls.Conn, error) {
	if port < MinPayloadPort || port > MaxPayloadPort {
		return nil, fmt.Errorf("the device sent port %d, outside %d to %d", port, MinPayloadPort, MaxPayloadPort)
	}
	conn, err := l.dialPort(ctx, port)
	if err != nil {
		return nil, err
	}
	setUserTimeout(conn)
	tc := tls.Client(conn, clientConfig(l.provider.cfg.Cert))
	_ = tc.SetDeadline(time.Now().Add(15 * time.Second))
	if err := tc.HandshakeContext(ctx); err != nil {
		tc.Close()
		return nil, fmt.Errorf("tunnel TLS: %w", err)
	}
	if err := l.checkPeer(tc); err != nil {
		tc.Close()
		return nil, err
	}
	_ = tc.SetDeadline(time.Time{})
	return tc, nil
}

// dialPort opens a TCP connection to port on the peer, from the local IP of
// the link. Flux for Android takes a payload, tunnel, or stream connection
// only from the address of the link. Without the local IP, the kernel can
// choose another source address, for example on a computer with 2
// addresses on the network.
func (l *Link) dialPort(ctx context.Context, port int) (net.Conn, error) {
	d := net.Dialer{Timeout: 10 * time.Second}
	if l.conn != nil {
		if a, ok := l.conn.LocalAddr().(*net.TCPAddr); ok {
			d.LocalAddr = &net.TCPAddr{IP: a.IP, Zone: a.Zone}
		}
	}
	host := ""
	if l.Addr != nil {
		host = (&net.IPAddr{IP: l.Addr.IP, Zone: l.Addr.Zone}).String()
	}
	return d.DialContext(ctx, "tcp", net.JoinHostPort(host, fmt.Sprint(port)))
}

// pushPayload sends a packet with a payload through a tunnel.
func (l *Link) pushPayload(ctx context.Context, p *proto.Packet, r io.Reader, size int64, progress func(int64)) error {
	id := l.NewTunnelID()
	p.PayloadSize = size
	p.PayloadTransferInfo = &proto.TransferInfo{Tunnel: id}
	if err := l.SendContext(ctx, p); err != nil {
		l.CancelTunnel(id)
		return err
	}
	tc, err := l.OpenTunnel(ctx, id)
	if err != nil {
		return err
	}
	defer tc.Close()
	stop := context.AfterFunc(ctx, func() { tc.Close() })
	defer stop()
	_, err = io.Copy(tc, &progressReader{r: r, fn: progress})
	return err
}
