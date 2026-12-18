package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// All state mutations run under the directory lock. Public mode is explicit:
// no ACCESS_DIR means no device grants are needed.
type Policy struct {
	dir, counter, ledger string
	rooms, relays        int
	budget               int64
	usage                Monthly
	fault                bool
	last                 time.Time
}
type Monthly struct {
	Month       string
	Bytes, Last int64
}

func limit(key string, fallback int64) int64 {
	s := os.Getenv(key)
	if s == "" {
		return fallback
	}
	n, err := strconv.ParseInt(s, 10, 63)
	if err != nil || n < 0 {
		log.Fatalf("invalid %s", key)
	}
	return n
}
func loadPolicy() *Policy {
	p := &Policy{dir: os.Getenv("ACCESS_DIR"), counter: os.Getenv("TURN_TX_COUNTER"), ledger: os.Getenv("TURN_LEDGER"),
		rooms: int(limit("MAX_ROOMS", 2048)), relays: int(limit("MAX_RELAYS", 4096)), budget: limit("MONTH_BYTES", 0)}
	if p.rooms > 2048 || p.relays > 4096 {
		log.Fatal("capacity outside directory bounds")
	}
	if p.dir != "" {
		if len(p.invite()) < 12 {
			log.Fatal("private directory requires a valid invite file")
		}
		if err := os.MkdirAll(filepath.Join(p.dir, "grants"), 0700); err != nil {
			log.Fatal("cannot open grants directory")
		}
	}
	if p.counter != "" || p.ledger != "" || p.budget > 0 {
		if p.counter == "" || p.ledger == "" {
			log.Fatal("TURN_TX_COUNTER and TURN_LEDGER must be configured together")
		}
		data, e := os.ReadFile(p.ledger)
		if e == nil {
			if _, e = fmt.Sscan(string(data), &p.usage.Month, &p.usage.Bytes, &p.usage.Last); e != nil || p.usage.Bytes < 0 || p.usage.Last < 0 {
				log.Fatal("invalid monthly ledger")
			}
		} else if !os.IsNotExist(e) {
			log.Fatal("cannot open monthly ledger")
		}
		if err := p.meter(time.Now()); err != nil {
			log.Fatal("cannot initialize monthly traffic counter")
		}
	}
	return p
}
func (p *Policy) invite() string {
	b, e := os.ReadFile(filepath.Join(p.dir, "invite"))
	if e != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// The server stores only a non-reversible identifier of a random bearer grant.
func grantID(bearer string) string {
	h := sha256.Sum256([]byte(bearer))
	return hex.EncodeToString(h[:16])
}
func (p *Policy) valid(id string) bool {
	if p.dir == "" {
		return true
	}
	if len(id) != 32 {
		return false
	}
	info, e := os.Stat(filepath.Join(p.dir, "grants", id))
	return e == nil && info.Mode().IsRegular()
}
func (p *Policy) authorize(c Command) Msg {
	if p.dir == "" {
		return Msg{"op": "authorized"}
	}
	if c.Pass == "" {
		if p.valid(grantID(c.Device)) {
			return Msg{"op": "authorized", "id": grantID(c.Device)}
		}
		if c.Device != "" {
			return Msg{"op": "error", "why": "revoked"}
		}
		return Msg{"op": "error", "why": "invite"}
	}
	if len(c.Pass) < 12 || len(c.Pass) > 256 || !equal(c.Pass, p.invite()) {
		return Msg{"op": "error", "why": "invite"}
	}
	token := randomToken()
	id := grantID(token)
	if err := os.WriteFile(filepath.Join(p.dir, "grants", id), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0600); err != nil {
		return Msg{"op": "error", "why": "busy"}
	}
	return Msg{"op": "authorized", "device": token, "id": id}
}
func (p *Policy) meter(now time.Time) error {
	if p.counter == "" {
		return nil
	}
	data, e := os.ReadFile(p.counter)
	if e != nil {
		return e
	}
	n, e := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 63)
	if e != nil || n < 0 {
		return errors.New("bad counter")
	}
	month := now.UTC().Format("2006-01")
	m := p.usage
	if month != m.Month {
		m = Monthly{Month: month, Last: n}
	}
	if n < m.Last {
		m.Last = 0
	}
	m.Bytes += n - m.Last
	m.Last = n
	if m == p.usage {
		return nil
	}
	buf := []byte(fmt.Sprintf("%s %d %d\n", m.Month, m.Bytes, m.Last))
	if err := os.WriteFile(p.ledger+".new", buf, 0600); err != nil {
		return err
	}
	if err := os.Rename(p.ledger+".new", p.ledger); err != nil {
		return err
	}
	p.usage = m
	return nil
}
func (p *Policy) exhausted() bool { return p.fault || p.budget > 0 && p.usage.Bytes >= p.budget }
func (d *Directory) relayed() int {
	n := 0
	for _, r := range d.rooms {
		for _, m := range r.seats[1:] {
			if m != nil && m.path == "relay" {
				n++
			}
		}
	}
	return n
}
func (d *Directory) relayLimit() string {
	if d.policy.exhausted() {
		return "traffic"
	}
	if d.policy.relays == 0 {
		return "directOnly"
	}
	if d.relayed() >= d.policy.relays {
		return "relayFull"
	}
	return ""
}

// At capacity only refresh TURN for a link already using a relay.
// A host's configuration is shared across its current links on renewal.
func (d *Directory) ice(r *Room, m *Member) []Msg {
	active := m.path == "relay"
	if m.seat == 0 {
		for _, peer := range r.seats[1:] {
			if peer != nil && peer.path == "relay" && d.policy.valid(peer.grant) {
				active = true
			}
		}
	}
	list := iceConfig()
	if !d.policy.valid(m.grant) || d.policy.exhausted() || d.policy.relays == 0 || (!active && d.relayed() >= d.policy.relays) {
		stun := []Msg{}
		for _, s := range list {
			if s["username"] == nil {
				stun = append(stun, s)
			}
		}
		return stun
	}
	return list
}
func (d *Directory) guard(r *Room, m *Member) bool {
	why := ""
	if !d.policy.valid(m.grant) {
		why = "revoked"
	} else if m.path == "relay" && d.policy.exhausted() {
		why = "traffic"
	}
	if why == "" {
		return true
	}
	d.denied++
	m.send(Msg{"op": "error", "why": why})
	d.remove(r, m)
	return false
}
