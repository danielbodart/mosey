// Package live connects the mods to a real herdr-core: it starts `hc
// connect` on the "server" side of a simulated lossy network, carries its
// stdin and stdout over one mosey channel stream (internal/channel, D15)
// on internal/testkit/netsim, and speaks hc's framed JSON-RPC on the "client"
// side, feeding events.subscribe into a world.World.
//
// That is the shape a herdr-on-mosey client would have: the core's API
// rides the session's reliable channel, beside SSP's screen state.
package live

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os/exec"
	"time"

	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
)

// datagrams is channel.Datagrams on a netsim socket: one channel frame
// body per packet. In mosey the transport encrypts and frames these; the
// spike leaves that out, as the loss and the delay are what matter here.
type datagrams struct {
	c    *netsim.Conn
	peer netip.AddrPort
}

func (d datagrams) SendChannel(b []byte) error {
	_, err := d.c.WriteToAddrPort(b, d.peer)
	return err
}

func (d datagrams) RecvChannel(ctx context.Context) ([]byte, error) {
	buf := make([]byte, 65536)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		d.c.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		n, _, err := d.c.ReadFromAddrPort(buf)
		if err != nil {
			var te interface{ Timeout() bool }
			if errors.As(err, &te) && te.Timeout() {
				continue
			}
			return nil, err
		}
		return buf[:n], nil
	}
}

// streamHC is the one stream type the spike uses: a connection to hc.
const streamHC = 0x48

// Path is a simulated network path and the two muxes on it.
type Path struct {
	Net            *netsim.Network
	Client, Server *channel.Mux
}

// Carry makes a path with the given one-way delay and loss each way, starts
// `hcCmd connect` when the client opens a stream, and returns that
// stream: hc's stdin and stdout, across the lossy path.
func Carry(ctx context.Context, seed uint64, delay time.Duration, loss float64, hcCmd []string) (*Path, *channel.Stream, error) {
	n := netsim.New(seed)
	ch, sh := n.NewHost("laptop"), n.NewHost("server")
	p := netsim.LinkParams{Delay: delay, Jitter: delay / 10, Loss: loss}
	n.Connect(ch, sh, p)
	n.Connect(sh, ch, p)
	ca := netip.MustParseAddrPort("10.0.0.1:4000")
	sa := netip.MustParseAddrPort("10.0.0.2:60001")
	cc, err := ch.Listen(ca)
	if err != nil {
		return nil, nil, err
	}
	sc, err := sh.Listen(sa)
	if err != nil {
		return nil, nil, err
	}
	server := channel.NewMux(datagrams{sc, ca}, channel.Config{Role: channel.Server, Accept: func(ctx context.Context, typ uint8) (func(*channel.Stream), error) {
		if typ != streamHC {
			return nil, channel.ErrRefused
		}
		cmd := exec.Command(hcCmd[0], append(hcCmd[1:], "connect")...)
		stdin, err := cmd.StdinPipe()
		if err != nil {
			return nil, err
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return nil, err
		}
		if err := cmd.Start(); err != nil {
			return nil, fmt.Errorf("starting hc connect: %w", err)
		}
		return func(s *channel.Stream) {
			go func() {
				io.Copy(stdin, s)
				stdin.Close()
			}()
			io.Copy(s, stdout)
			s.CloseWrite()
			cmd.Wait()
		}, nil
	}})
	client := channel.NewMux(datagrams{cc, sa}, channel.Config{Role: channel.Client})
	go server.Run(ctx)
	go client.Run(ctx)
	s, err := client.Open(ctx, streamHC)
	if err != nil {
		return nil, nil, fmt.Errorf("opening the hc stream: %w", err)
	}
	return &Path{Net: n, Client: client, Server: server}, s, nil
}
