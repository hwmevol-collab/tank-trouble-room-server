// Room directory and signalling only. Game data never enters the WebSocket.
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"flag"
	"github.com/coder/websocket"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const protocol = 4
const expansion = "mayhem-1"

func capacity(c Command) bool {
	if c.Game == "M8" {
		return c.Cap >= 2 && c.Cap <= 8 && !c.Bot && c.Extension == expansion
	}
	return (c.Game == "TT3" || c.Game == "") && c.Cap >= 2 && c.Cap <= 3 && (!c.Bot || c.Cap == 2)
}
func (r *Room) compatible(c Command) bool {
	if !capacity(c) {
		return false
	}
	for i, p := range r.seats {
		if p != nil && (i >= c.Cap || c.Game == "M8" && p.extension != expansion) {
			return false
		}
	}
	return true
}

type Msg map[string]any
type Command struct {
	Op, Code, Name, Game, Version, Token, Path string
	Extension, Pass, Device                    string
	V, Cap, To, Link                           int
	Ready, Bot                                 bool
	Data                                       json.RawMessage
}
type socket struct {
	conn   *websocket.Conn
	out    chan []byte
	room   *Room
	member *Member
}
type Member struct {
	extension, grant string
	seat, link       int
	token, key       string
	active           *socket
	until            time.Time
	ready            bool
	path             string
	nextDial         time.Time
	budget           bucket
}
type Room struct {
	code, name   string
	mayhem       bool
	seats        [8]*Member
	cap          int
	bot, playing bool
	nextICE      time.Time
}
type bucket struct {
	count int
	end   time.Time
}
type Directory struct {
	policy *Policy
	sync.Mutex
	rooms                                           map[string]*Room
	limits                                          map[string]bucket
	serial, renewals                                int
	ttl                                             time.Duration
	created, joined, resumed, direct, relay, denied int
}

var received, sent, connected atomic.Int64
var iceConfig func() []Msg

func randomToken() string {
	b := make([]byte, 24)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
func equal(a, b string) bool { return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func newDir(ttl time.Duration) *Directory {
	return &Directory{policy: &Policy{rooms: 2048, relays: 4096}, rooms: map[string]*Room{}, limits: map[string]bucket{}, ttl: ttl}
}
func (d *Directory) code() string {
	for i := 0; i < 64; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(900000))
		if err != nil {
			return ""
		}
		code := big.NewInt(n.Int64() + 100000).String()
		if d.rooms[code] == nil {
			return code
		}
	}
	return ""
}
func (m *Member) send(msg Msg) {
	if m == nil || m.active == nil {
		return
	}
	m.active.send(msg)
}
func (c *socket) send(msg Msg) {
	b, _ := json.Marshal(msg)
	select {
	case c.out <- b:
	default:
		if c.conn != nil {
			go c.conn.CloseNow()
		}
	}
}
func (d *Directory) remove(r *Room, m *Member) {
	if m.seat == 0 {
		delete(d.rooms, r.code)
		for _, p := range r.seats {
			if p != nil {
				p.send(Msg{"op": "closed"})
				if p.active != nil {
					p.active.member = nil
				}
				p.active = nil
			}
		}
	} else {
		r.seats[m.seat] = nil
		if !r.mayhem && !r.playing && m.seat == 1 && r.seats[2] != nil {
			p := r.seats[2]
			r.seats[2] = nil
			r.seats[1] = p
			p.ready = false
			p.seat = 1
			r.seats[0].send(Msg{"op": "seat", "link": p.link, "seat": 1})
		}
		r.seats[0].send(Msg{"op": "gone", "link": m.link})
		if m.active != nil {
			m.active.member = nil
		}
		m.active = nil
	}
}
func (d *Directory) expire(now time.Time) {
	d.Lock()
	defer d.Unlock()
	if now.Sub(d.policy.last) >= 5*time.Second {
		d.policy.last = now
		d.policy.fault = d.policy.meter(now) != nil
	}
	for k, b := range d.limits {
		if now.After(b.end) {
			delete(d.limits, k)
		}
	}
	for _, r := range d.rooms {
		for _, m := range r.seats {
			if m != nil && !d.guard(r, m) {
				if m.seat == 0 {
					break
				}
				continue
			}
			if m != nil && now.After(m.until) {
				m.send(Msg{"op": "error", "why": "expired"})
				d.remove(r, m)
				if m.seat == 0 {
					break
				}
			}
		}
	}
}
func (d *Directory) request(c *socket, cmd Command, ip string) {
	d.Lock()
	defer d.Unlock()
	now := time.Now()
	fail := func(s string) { d.denied++; c.send(Msg{"op": "error", "why": s}) }
	r, m := c.room, c.member
	if m == nil {
		if r != nil {
			return
		} // displaced socket
		b := d.limits[ip]
		if now.After(b.end) {
			b = bucket{0, now.Add(time.Minute)}
		}
		b.count++
		d.limits[ip] = b
		if b.count > 45 {
			fail("busy")
			return
		}
		if (cmd.Game != "TT3" && !(cmd.Op == "create" && cmd.Game == "M8" && cmd.Extension == expansion)) || cmd.V != protocol || cmd.Version != "0.3.1" {
			fail("version")
			return
		}
		if cmd.Op == "authorize" {
			response := d.policy.authorize(cmd)
			if response["op"] == "error" {
				d.denied++
			}
			c.send(response)
			return
		}
		grant := grantID(cmd.Device)
		if !d.policy.valid(grant) {
			if cmd.Device != "" {
				fail("revoked")
			} else {
				fail("invite")
			}
			return
		}
		switch cmd.Op {
		case "create":
			if !capacity(cmd) || strings.TrimSpace(cmd.Name) == "" || len([]rune(cmd.Name)) > 36 {
				fail("invalid")
				return
			}
			if len(d.rooms) >= d.policy.rooms {
				fail("capacity")
				return
			}
			code := d.code()
			if code == "" {
				fail("busy")
				return
			}
			r = &Room{mayhem: cmd.Game == "M8", nextICE: now.Add(2 * turnTTL / 3), code: code, name: cmd.Name, cap: cmd.Cap, bot: cmd.Bot}
			d.rooms[code] = r
			d.created++
			m = &Member{ready: true, token: randomToken()}
			r.seats[0] = m
		case "join", "resume":
			r = d.rooms[cmd.Code]
			if r == nil || now.After(r.seats[0].until) || !d.policy.valid(r.seats[0].grant) {
				fail("missing")
				return
			}
			if r.mayhem && cmd.Extension != expansion {
				fail("version")
				return
			}
			if cmd.Op == "join" {
				if r.playing {
					fail("started")
					return
				}
				if r.seats[0].active == nil {
					fail("away")
					return
				}
				for i := 1; i < r.cap; i++ {
					if r.seats[i] == nil {
						m = &Member{seat: i, token: randomToken()}
						r.seats[i] = m
						break
					}
				}
				if m == nil {
					fail("full")
					return
				}
				d.joined++
			} else {
				for _, p := range r.seats {
					if p != nil && (d.policy.dir == "" || p.grant == grant) && equal(p.token, cmd.Token) && now.Before(p.until) {
						m = p
						break
					}
				}
				if m == nil {
					fail("expired")
					return
				}
				if m.active != nil {
					m.active.member = nil
					m.active.send(Msg{"op": "replaced"})
				}
				d.resumed++
			}
		default:
			fail("invalid")
			return
		}
		m.grant = grant
		m.extension = cmd.Extension
		c.member = m
		c.room = r
		m.active = c
		m.until = now.Add(d.ttl)
		if m.seat > 0 && cmd.Op == "join" {
			d.serial++
			m.link = d.serial
			m.key = randomToken()
		}
		m.send(Msg{"op": "bound", "extension": expansion, "lounge": true, "limit": d.relayLimit(), "code": r.code, "seat": m.seat, "link": m.link, "token": m.token, "key": m.key, "name": r.name, "cap": r.cap, "bot": r.bot, "ice": d.ice(r, m)})
		if r.mayhem && cmd.Extension != expansion {
			fail("version")
			return
		}
		if cmd.Op == "join" {
			d.peer(r, m)
		}
		if cmd.Op == "resume" && m.seat == 0 {
			for _, p := range r.seats[1:] {
				if p != nil && p.active != nil {
					d.peer(r, p)
				}
			}
		}
		return
	}
	if m.active != c || d.rooms[r.code] != r {
		return
	}
	if !d.guard(r, m) {
		return
	}
	m.until = now.Add(d.ttl)
	switch cmd.Op {
	case "beat":
		if m.seat == 0 && hasTURN && !now.Before(r.nextICE) {
			// Send the new credentials to answering peers before the offerer.
			for _, p := range r.seats[1:] {
				if p != nil && p.active != nil && now.Before(p.until) && d.guard(r, p) {
					p.send(Msg{"op": "ice", "ice": d.ice(r, p)})
				}
			}
			m.send(Msg{"op": "ice", "ice": d.ice(r, m)})
			r.nextICE = now.Add(2 * turnTTL / 3)
			d.renewals++
		}
		m.send(Msg{"op": "alive"})
	case "leave":
		d.remove(r, m)
	case "redial":
		if m.seat == 0 {
			return
		}
		if r.seats[0].active == nil || now.Before(m.nextDial) {
			m.send(Msg{"op": "waiting"})
			return
		}
		m.nextDial = now.Add(time.Second)
		d.serial++
		m.link = d.serial
		m.key = randomToken()
		m.path = ""
		m.send(Msg{"op": "dial", "limit": d.relayLimit(), "link": m.link, "key": m.key, "ice": d.ice(r, m)})
		d.peer(r, m)
	case "signal":
		if !now.Before(m.budget.end) {
			m.budget = bucket{0, now.Add(10 * time.Second)}
		}
		m.budget.count += len(cmd.Data)
		if m.budget.count > 256<<10 || !validSignal(cmd.Data, m.seat == 0) {
			d.denied++
			return
		}
		if m.seat == 0 {
			for _, p := range r.seats[1:] {
				if p != nil && p.link == cmd.To {
					p.send(Msg{"op": "signal", "link": p.link, "data": cmd.Data})
				}
			}
		} else if cmd.Link == m.link {
			r.seats[0].send(Msg{"op": "signal", "link": m.link, "data": cmd.Data})
		}
	case "lobby":
		// Retain authenticated links, keys, code and host lease across matches.
		if m.seat != 0 || !r.compatible(cmd) {
			m.send(Msg{"op": "denied"})
			return
		}
		r.mayhem = cmd.Game == "M8"
		r.playing, r.cap, r.bot = false, cmd.Cap, cmd.Bot
		for _, guest := range r.seats[1:] {
			if guest != nil {
				guest.ready = false
			}
		}
		m.send(Msg{"op": "configured"})
	case "ready":
		if m.seat != 0 && !r.playing {
			m.ready = cmd.Ready
		}
	case "start":
		if m.seat != 0 || r.playing {
			return
		}
		count := 0
		for _, p := range r.seats[1:] {
			if p != nil {
				if !p.ready || p.active == nil {
					m.send(Msg{"op": "notReady"})
					return
				}
				count++
			}
		}
		if count == 0 {
			m.send(Msg{"op": "notReady"})
			return
		}
		r.playing = true
		m.send(Msg{"op": "started"})
	case "path":
		if m.seat > 0 && m.path != cmd.Path && (cmd.Path == "direct" || cmd.Path == "relay") {
			if cmd.Path == "relay" && (d.policy.exhausted() || d.relayed() >= d.policy.relays) {
				if d.policy.exhausted() {
					fail("traffic")
				} else {
					fail("relayFull")
				}
				d.remove(r, m)
				return
			}
			m.path = cmd.Path
			if cmd.Path == "relay" {
				d.relay++
			} else {
				d.direct++
			}
		}
	}
}

// Accept only one ICE candidate or the expected SDP direction.
func validSignal(raw json.RawMessage, host bool) bool {
	var v struct {
		SDP       *struct{ Type, SDP string }
		Candidate *struct{ Candidate string }
	}
	if len(raw) == 0 || len(raw) > 49152 || json.Unmarshal(raw, &v) != nil {
		return false
	}
	if v.SDP != nil {
		return v.Candidate == nil && ((host && v.SDP.Type == "offer") || (!host && v.SDP.Type == "answer")) && strings.HasPrefix(v.SDP.SDP, "v=0")
	}
	return v.Candidate != nil && len(raw) < 4096 && strings.HasPrefix(v.Candidate.Candidate, "candidate:")
}
func (d *Directory) peer(r *Room, m *Member) {
	if d.policy.valid(r.seats[0].grant) {
		r.seats[0].send(Msg{"op": "peer", "link": m.link, "seat": m.seat, "key": m.key, "ice": d.ice(r, m)})
	}
}
func (d *Directory) serve(w http.ResponseWriter, r *http.Request) {
	if connected.Load() >= 4096 {
		http.Error(w, "busy", 503)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{"arena://local", "https://arena.local"}})
	if err != nil {
		return
	}
	connected.Add(1)
	defer connected.Add(-1)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer conn.CloseNow()
	conn.SetReadLimit(65536)
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if net.ParseIP(ip).IsLoopback() && net.ParseIP(r.Header.Get("X-Real-IP")) != nil {
		ip = r.Header.Get("X-Real-IP")
	}
	c := &socket{conn: conn, out: make(chan []byte, 64)}
	defer func() {
		d.Lock()
		defer d.Unlock()
		if m := c.member; m != nil && m.active == c {
			m.active = nil
			m.until = time.Now().Add(d.ttl)
		}
	}()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case b := <-c.out:
				deadline, stop := context.WithTimeout(ctx, 5*time.Second)
				err := conn.Write(deadline, websocket.MessageText, b)
				stop()
				if err != nil {
					cancel()
					return
				}
				sent.Add(int64(len(b)))
			}
		}
	}()
	start := time.Now()
	count, volume := 0, 0
	for {
		timeout, stop := context.WithTimeout(ctx, d.ttl)
		kind, data, err := conn.Read(timeout)
		stop()
		if err != nil || kind != websocket.MessageText {
			return
		}
		if time.Since(start) > time.Second {
			start = time.Now()
			count, volume = 0, 0
		}
		count++
		volume += len(data)
		if count > 128 || volume > 320<<10 {
			return
		}
		received.Add(int64(len(data)))
		var cmd Command
		if json.Unmarshal(data, &cmd) != nil {
			return
		}
		d.request(c, cmd, ip)
	}
}
func (d *Directory) stats() Msg {
	d.Lock()
	defer d.Unlock()
	active, ready := 0, 0
	for _, r := range d.rooms {
		if r.playing {
			active++
		}
		for _, m := range r.seats {
			if m != nil && m.ready {
				ready++
			}
		}
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	return Msg{"activeRelays": d.relayed(), "monthBytes": d.policy.usage.Bytes, "meterFault": d.policy.fault, "renewals": d.renewals, "rooms": len(d.rooms), "playing": active, "readySeats": ready, "connections": connected.Load(), "created": d.created, "joined": d.joined, "resumes": d.resumed, "rejected": d.denied, "direct": d.direct, "relay": d.relay, "signalRx": received.Load(), "signalTx": sent.Load(), "turnRx": turnRx.Load(), "turnTx": turnTx.Load(), "heapBytes": mem.HeapAlloc}
}
func main() {
	addr := flag.String("listen", "127.0.0.1:8787", "signalling listen address")
	cert := flag.String("cert", "", "server certificate PEM")
	key := flag.String("key", "", "server private key file")
	relay := flag.String("relay", "", "local test: run embedded TURN on this private IPv4")
	flag.Parse()
	iceConfig = setupICE(*relay)
	d := newDir(22 * time.Second)
	d.policy = loadPolicy()
	go func() {
		n := 0
		for now := range time.Tick(time.Second) {
			d.expire(now)
			n++
			if n%60 == 0 {
				b, _ := json.Marshal(d.stats())
				log.Println(string(b))
			}
		}
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("/signal", d.serve)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok\n")) })
	mux.HandleFunc("/stats", func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if !net.ParseIP(host).IsLoopback() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(d.stats())
	})
	server := http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 8192}
	log.Println("arena v4 listening", *addr)
	if *cert != "" {
		log.Fatal(server.ListenAndServeTLS(*cert, *key))
	}
	host, _, _ := net.SplitHostPort(*addr)
	if !net.ParseIP(host).IsLoopback() && os.Getenv("BEHIND_PROXY") != "1" {
		log.Fatal("TLS or local proxy required")
	}
	log.Fatal(server.ListenAndServe())
}
