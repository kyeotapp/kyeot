package server

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

const sendQueue = 256

// peer is one websocket connection. Sends are queued and a dedicated goroutine writes them in order.
// A peer can be registered before its handshake ends: sends queue until open.
type peer struct {
	conn    *websocket.Conn // set once by open
	opened  chan struct{}
	out     chan []byte
	ctx     context.Context
	cancel  context.CancelFunc
	closing atomic.Bool
	device  string // app screens only: the device id the app sent with X-Kyeot-Device. Empty from a web tab or an older app. Set before attach, never changed
}

func newPeer(parent context.Context) *peer {
	ctx, cancel := context.WithCancel(parent)
	return &peer{opened: make(chan struct{}), out: make(chan []byte, sendQueue), ctx: ctx, cancel: cancel}
}

// open attaches the accepted connection and starts writing what was queued.
func (p *peer) open(conn *websocket.Conn) {
	p.conn = conn
	close(p.opened)
	go p.writeLoop()
}

// send never blocks. If the queue fills, the connection is treated as slow and dropped.
func (p *peer) send(v any) {
	data, _ := json.Marshal(v)
	p.sendRaw(data)
}

func (p *peer) sendRaw(data []byte) {
	if p.closing.Load() {
		return
	}
	select {
	case p.out <- data:
	case <-p.ctx.Done():
	default:
		p.close(websocket.StatusPolicyViolation, "send queue full")
	}
}

// close does not wait (called under the hub lock). The close code is only delivered if cancel runs after the handshake.
func (p *peer) close(code websocket.StatusCode, reason string) {
	if !p.closing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		select {
		case <-p.opened:
		case <-p.ctx.Done():
		}
		select {
		case <-p.opened: // opened wins when both are ready
			p.conn.Close(code, reason)
		default:
		}
		p.cancel()
	}()
}

func (p *peer) writeLoop() {
	for {
		select {
		case <-p.ctx.Done():
			return
		case data := <-p.out:
			ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
			err := p.conn.Write(ctx, websocket.MessageText, data)
			cancel()
			if err != nil {
				p.cancel()
				return
			}
		}
	}
}

// pingLoop drops unresponsive connections; when a Mac sleeps, TCP doesn't notice the break.
func (p *peer) pingLoop(every time.Duration, onPong func()) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-t.C:
			ctx, cancel := context.WithTimeout(p.ctx, every)
			err := p.conn.Ping(ctx)
			cancel()
			if err != nil {
				p.close(websocket.StatusGoingAway, "ping timeout")
				return
			}
			if onPong != nil {
				onPong()
			}
		}
	}
}
