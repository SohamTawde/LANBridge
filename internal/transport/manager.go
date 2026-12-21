package transport

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	identity "github.com/soham/lanbridge/internal/crypto"
	"github.com/soham/lanbridge/internal/discovery"
	"github.com/soham/lanbridge/internal/protocol"
)

const heartbeat = 10 * time.Second

type request struct {
	frame  protocol.Frame
	result chan error
}
type Session struct {
	PeerID     string
	Outbound   bool
	high, bulk chan request
	done       chan struct{}
	incoming   chan protocol.Frame
	pongs      chan uint64
}

func (s *Session) Incoming() <-chan protocol.Frame { return s.incoming }
func (s *Session) Done() <-chan struct{}           { return s.done }

// Send waits for the socket write or cancellation. Frames on distinct stream IDs
// can be sent concurrently. Callers serialize ordered frames within a stream.
func (s *Session) Send(ctx context.Context, f protocol.Frame) error {
	if err := f.Validate(); err != nil {
		return err
	}
	if f.Type == protocol.MsgPing || f.Type == protocol.MsgPairReq || f.Type == protocol.MsgPairAck {
		return errors.New("reserved transport message")
	}
	return s.enqueue(ctx, f.Clone())
}
func (s *Session) enqueue(ctx context.Context, f protocol.Frame) error {
	q := s.high
	if f.Type == protocol.MsgFileChunk {
		q = s.bulk
	}
	req := request{f, make(chan error, 1)}
	select {
	case <-ctx.Done():
		f.Release()
		return ctx.Err()
	case <-s.done:
		f.Release()
		return net.ErrClosed
	case q <- req:
		// Only the writer may release this payload, even if Send is canceled.
	}
	select {
	case err := <-req.result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-s.done:
		return net.ErrClosed
	}
}

func (s *Session) write(ctx context.Context, c net.Conn) error {
	for {
		var req request
		select {
		case req = <-s.high:
		default:
			select {
			case <-ctx.Done():
				return ctx.Err()
			case req = <-s.high:
			case req = <-s.bulk:
			}
		}
		if err := c.SetWriteDeadline(time.Now().Add(heartbeat)); err != nil {
			req.frame.Release()
			return err
		}
		err := protocol.WriteFrame(c, req.frame)
		req.frame.Release()
		req.result <- err
		if err != nil {
			return err
		}
	}
}

func (s *Session) read(ctx context.Context, c net.Conn) error {
	for {
		if err := c.SetReadDeadline(time.Now().Add(3 * heartbeat)); err != nil {
			return err
		}
		f, err := protocol.ReadFrame(c)
		if err != nil {
			return err
		}
		switch f.Type {
		case protocol.MsgPing:
			// Ping and pong share a type. FIN marks the reply, preventing echo loops.
			if len(f.Payload) != 8 || (f.Flags != 0 && f.Flags != protocol.FlagFIN) {
				return errors.New("invalid heartbeat")
			}
			if f.Flags == 0 {
				f.Flags = protocol.FlagFIN
				if err = s.enqueue(ctx, f); err != nil {
					return err
				}
			} else {
				select {
				case s.pongs <- binary.BigEndian.Uint64(f.Payload):
				default:
					return errors.New("unexpected extra heartbeat reply")
				}
			}
		case protocol.MsgPairReq, protocol.MsgPairAck:
			return errors.New("unexpected pairing frame on trusted session")
		default:
			select {
			case s.incoming <- f:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
}

func (s *Session) ping(ctx context.Context, interval time.Duration) error {
	start := time.Now()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			var stamp [8]byte
			binary.BigEndian.PutUint64(stamp[:], uint64(time.Since(start)))
			if err := s.enqueue(ctx, protocol.Frame{Type: protocol.MsgPing, Payload: stamp[:]}); err != nil {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
				return errors.New("heartbeat reply timed out")
			case reply := <-s.pongs:
				if reply != binary.BigEndian.Uint64(stamp[:]) {
					return errors.New("heartbeat reply mismatch")
				}
			}
		}
	}
}

type Manager struct {
	Identity    *identity.Identity
	Dir         string
	AllowPublic bool
	// Ready receives each authenticated session. Read Incoming until it closes.
	Ready  chan<- *Session
	mu     sync.Mutex
	active map[string]connection
}
type connection struct {
	conn     *tls.Conn
	outbound bool
}

func (m *Manager) run(ctx context.Context, c *tls.Conn, outbound bool) error {
	defer c.Close()
	handshake, cancelHandshake := context.WithTimeout(ctx, 10*time.Second)
	err := c.HandshakeContext(handshake)
	cancelHandshake()
	if err != nil {
		return err
	}
	pub := c.ConnectionState().PeerCertificates[0].PublicKey.(ed25519.PublicKey)
	id := identity.DeviceID(pub)
	m.mu.Lock()
	if old, ok := m.active[id]; ok {
		// If both devices dial, agree on the connection opened by the smaller ID.
		if old.outbound == outbound || outbound != (m.Identity.ID < id) {
			m.mu.Unlock()
			return errors.New("peer already connected")
		}
		old.conn.NetConn().Close()
	}
	if m.active == nil {
		m.active = make(map[string]connection)
	}
	m.active[id] = connection{c, outbound}
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		if m.active[id].conn == c {
			delete(m.active, id)
		}
		m.mu.Unlock()
	}()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s := &Session{
		PeerID: id, Outbound: outbound, high: make(chan request, 16), bulk: make(chan request, 4),
		done: make(chan struct{}), incoming: make(chan protocol.Frame, 16), pongs: make(chan uint64, 1),
	}
	defer close(s.incoming)
	defer close(s.done)
	errs := make(chan error, 3)
	go func() { errs <- s.write(ctx, c) }()
	go func() { errs <- s.read(ctx, c) }()
	go func() { errs <- s.ping(ctx, heartbeat) }()
	ready := m.Ready
	workers := 3
	for workers == 3 {
		select {
		case ready <- s:
			ready = nil
		case <-ctx.Done():
			err = ctx.Err()
			goto shutdown
		case err = <-errs:
			workers--
		}
	}
shutdown:
	cancel()
	c.NetConn().Close()
	for ; workers > 0; workers-- {
		<-errs
	}
	return err
}

func (m *Manager) serveConn(ctx context.Context, conn net.Conn) error {
	return m.run(ctx, tls.Server(conn, m.Identity.TrustedTLS(m.Dir, "")), false)
}

// Serve owns l and closes it when ctx ends.
func (m *Manager) Serve(ctx context.Context, l net.Listener) error {
	defer l.Close()
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	children, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	for {
		conn, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		addr, err := netip.ParseAddrPort(conn.RemoteAddr().String())
		if err != nil || !discovery.AllowedAddr(addr.Addr(), m.AllowPublic) {
			conn.Close()
			continue
		}
		wg.Add(1)
		go func() { defer wg.Done(); m.serveConn(children, conn) }()
	}
}

// Connect keeps a pinned peer connected until cancellation, with a bounded retry delay.
func (m *Manager) Connect(ctx context.Context, target netip.AddrPort, peerID string) error {
	if peerID == "" || target.Port() == 0 || !discovery.AllowedAddr(target.Addr(), m.AllowPublic) {
		return fmt.Errorf("invalid peer or target %v", target)
	}
	delay := 250 * time.Millisecond
	dialer := net.Dialer{Timeout: 10 * time.Second}
	for ctx.Err() == nil {
		conn, err := dialer.DialContext(ctx, "tcp", target.String())
		if err == nil {
			start := time.Now()
			m.run(ctx, tls.Client(conn, m.Identity.TrustedTLS(m.Dir, peerID)), true)
			if time.Since(start) >= 3*heartbeat {
				delay = 250 * time.Millisecond
			}
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		delay = min(30*time.Second, 2*delay)
	}
	return ctx.Err()
}
