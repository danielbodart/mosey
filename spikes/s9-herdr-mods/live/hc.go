package live

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"sync"
)

// hc's framed mode, from herdr-core's wire.rs and schema: after a JSON
// `hello` line with framed:true, every message is [channel u32 LE][kind
// u8][len u32 LE][payload]. Channel 0 carries JSON-RPC; a subscription's
// events come on their own channel as JSON lines, paced by CREDIT.
const (
	kindData   = 0
	kindCredit = 1
	kindClose  = 2
	headerLen  = 9
	// maxPayload is wire.rs's MAX_PAYLOAD: a longer frame is refused.
	maxPayload = 16 << 20
)

// Client is one framed hc connection.
type Client struct {
	w     io.Writer
	r     *bufio.Reader
	wmu   sync.Mutex
	mu    sync.Mutex
	next  int
	reply map[int]chan json.RawMessage
	// events gets each subscription's lines.
	events map[uint32]chan []byte
	early  map[uint32][][]byte
	Hello  json.RawMessage
	// Bytes counts what came from the core, for the findings.
	Bytes int
}

// Dial says hello on rw and switches it to framed mode.
func Dial(rw io.ReadWriter) (*Client, error) {
	c := &Client{w: rw, r: bufio.NewReader(rw), reply: map[int]chan json.RawMessage{},
		events: map[uint32]chan []byte{}, early: map[uint32][][]byte{}}
	if _, err := io.WriteString(rw, `{"jsonrpc":"2.0","id":0,"method":"hello","params":{"framed":true}}`+"\n"); err != nil {
		return nil, fmt.Errorf("sending hello: %w", err)
	}
	line, err := c.r.ReadBytes('\n')
	if err != nil {
		return nil, fmt.Errorf("reading the hello reply: %w", err)
	}
	var h struct {
		Result json.RawMessage
		Error  json.RawMessage
	}
	if err := json.Unmarshal(line, &h); err != nil {
		return nil, fmt.Errorf("parsing the hello reply: %w", err)
	}
	if h.Error != nil {
		return nil, fmt.Errorf("the core refused hello: %s", h.Error)
	}
	c.Hello = h.Result
	go c.read()
	return c, nil
}

func (c *Client) send(channel uint32, kind byte, payload []byte) error {
	var h [headerLen]byte
	binary.LittleEndian.PutUint32(h[0:4], channel)
	h[4] = kind
	binary.LittleEndian.PutUint32(h[5:9], uint32(len(payload)))
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if _, err := c.w.Write(append(h[:], payload...)); err != nil {
		return fmt.Errorf("writing a frame: %w", err)
	}
	return nil
}

func (c *Client) read() {
	var h [headerLen]byte
	for {
		if _, err := io.ReadFull(c.r, h[:]); err != nil {
			c.close()
			return
		}
		ch := binary.LittleEndian.Uint32(h[0:4])
		n := binary.LittleEndian.Uint32(h[5:9])
		if n > maxPayload {
			c.close()
			return
		}
		p := make([]byte, n)
		if _, err := io.ReadFull(c.r, p); err != nil {
			c.close()
			return
		}
		c.mu.Lock()
		c.Bytes += headerLen + int(n)
		c.mu.Unlock()
		if h[4] != kindData {
			continue
		}
		if ch == 0 {
			var m struct {
				ID     *int
				Result json.RawMessage
				Error  json.RawMessage
			}
			if json.Unmarshal(p, &m) != nil || m.ID == nil {
				continue
			}
			c.mu.Lock()
			r := c.reply[*m.ID]
			delete(c.reply, *m.ID)
			c.mu.Unlock()
			if r != nil {
				if m.Error != nil {
					r <- append([]byte(`{"error":`), append(m.Error, '}')...)
				} else {
					r <- m.Result
				}
			}
			continue
		}
		c.mu.Lock()
		if e, ok := c.events[ch]; ok {
			c.mu.Unlock()
			e <- p
			c.send(ch, kindCredit, binary.LittleEndian.AppendUint32(nil, n))
		} else {
			c.early[ch] = append(c.early[ch], p)
			c.mu.Unlock()
		}
	}
}

func (c *Client) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, r := range c.reply {
		close(r)
	}
	c.reply = map[int]chan json.RawMessage{}
	for _, e := range c.events {
		close(e)
	}
	c.events = map[uint32]chan []byte{}
}

// Call is one JSON-RPC request on channel 0.
func (c *Client) Call(method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	c.next++
	id := c.next
	r := make(chan json.RawMessage, 1)
	c.reply[id] = r
	c.mu.Unlock()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err := c.send(0, kindData, b); err != nil {
		return nil, err
	}
	res, ok := <-r
	if !ok {
		return nil, fmt.Errorf("%s: the connection closed", method)
	}
	if bytes.HasPrefix(res, []byte(`{"error":`)) {
		return nil, fmt.Errorf("%s: %s", method, res)
	}
	return res, nil
}

// Subscribe is events.subscribe: the snapshot of terminals, and a channel
// of the event lines that follow.
func (c *Client) Subscribe() ([]map[string]any, <-chan []byte, error) {
	res, err := c.Call("events.subscribe", map[string]any{})
	if err != nil {
		return nil, nil, err
	}
	var r struct {
		Channel   uint32
		Seq       uint64
		Terminals []map[string]any
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return nil, nil, fmt.Errorf("parsing the subscription: %w", err)
	}
	// Frames are not lines: a DATA frame may hold several event lines or
	// end in the middle of one (as herdr-app's EventLines says).
	frames := make(chan []byte, 256)
	e := make(chan []byte, 256)
	c.mu.Lock()
	c.events[r.Channel] = frames
	early := c.early[r.Channel]
	delete(c.early, r.Channel)
	c.mu.Unlock()
	go func() {
		defer close(e)
		var pending []byte
		split := func(p []byte) {
			pending = append(pending, p...)
			for {
				i := bytes.IndexByte(pending, '\n')
				if i < 0 {
					return
				}
				e <- append([]byte(nil), pending[:i]...)
				pending = pending[i+1:]
			}
		}
		for _, p := range early {
			split(p)
		}
		for p := range frames {
			split(p)
		}
	}()
	// The core sends events only against credit (wire.rs CREDIT).
	if err := c.send(r.Channel, kindCredit, binary.LittleEndian.AppendUint32(nil, 1<<20)); err != nil {
		return nil, nil, err
	}
	return r.Terminals, e, nil
}

// Terminals is terminal.list: the live terminals.
func (c *Client) Terminals() ([]map[string]any, error) {
	res, err := c.Call("terminal.list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var r struct{ Terminals []map[string]any }
	if err := json.Unmarshal(res, &r); err != nil {
		return nil, fmt.Errorf("parsing terminal.list: %w", err)
	}
	return r.Terminals, nil
}
