package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPrivateDirectory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ACCESS_DIR", root)
	t.Setenv("MAX_ROOMS", "1")
	t.Setenv("MAX_RELAYS", "1")
	t.Setenv("MONTH_BYTES", "100")
	t.Setenv("TURN_LEDGER", filepath.Join(root, "month"))
	t.Setenv("TURN_TX_COUNTER", filepath.Join(root, "tx"))
	write := func(f, v string) {
		if err := os.WriteFile(filepath.Join(root, f), []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	pass := randomToken()
	write("invite", pass)
	write("tx", "300")
	d := newDir(time.Minute)
	d.policy = loadPolicy()
	iceConfig = func() []Msg { return []Msg{{"username": "test"}} }
	sock := func() *socket { return &socket{out: make(chan []byte, 64)} }
	h, g, x := sock(), sock(), sock()
	read := func(c *socket, want string) Msg {
		t.Helper()
		select {
		case raw := <-c.out:
			var m Msg
			_ = json.Unmarshal(raw, &m)
			if m["op"] != want && m["why"] != want {
				t.Fatal("wrong reply", m["op"], m["why"], want)
			}
			return m
		default:
			t.Fatalf("missing %s", want)
		}
		return nil
	}
	send := func(c *socket, q Command) { q.Version = "0.3.1"; q.Game = "TT3"; q.V = protocol; d.request(c, q, "qa") }
	create := Command{Op: "create", Cap: 3, Name: "room"}
	send(h, create)
	read(h, "invite")
	send(h, Command{Op: "authorize", Pass: pass})
	grant := read(h, "authorized")
	create.Device = grant["device"].(string)
	send(h, create)
	room := read(h, "bound")
	send(x, create)
	read(x, "capacity")
	old := pass
	pass = randomToken()
	write("invite", pass)
	send(x, Command{Op: "authorize", Pass: old})
	read(x, "invite")
	send(x, Command{Op: "authorize", Device: create.Device})
	read(x, "authorized")
	for _, c := range []*socket{g, x} {
		send(c, Command{Op: "join", Code: room["code"].(string)})
		read(c, "invite")
		send(c, Command{Op: "authorize", Pass: pass})
		entry := read(c, "authorized")
		send(c, Command{Op: "join", Code: room["code"].(string), Device: entry["device"].(string)})
		bound, peer := read(c, "bound"), read(h, "peer")
		for _, msg := range []Msg{bound, peer} {
			if (len(msg["ice"].([]any)) > 0) != (c == g) {
				t.Fatal("new relay tickets must respect capacity on both sides")
			}
		}
		send(c, Command{Op: "path", Path: "relay"})
	}
	read(x, "relayFull")
	read(h, "gone")
	hasTURN = true
	h.room.nextICE = time.Now().Add(-time.Second)
	send(h, Command{Op: "beat"})
	hasTURN = false
	for _, c := range []*socket{h, g} {
		if len(read(c, "ice")["ice"].([]any)) != 1 {
			t.Fatal("active relay should renew even at capacity")
		}
	}
	read(h, "alive")
	write("tx", "401")
	d.expire(time.Now())
	read(g, "traffic")
	read(h, "gone")
	if len(d.ice(h.room, h.member)) > 0 || loadPolicy().usage.Bytes != 101 {
		t.Fatal("new ticket after cap or lost ledger")
	}
	if err := os.Rename(filepath.Join(root, "grants", fmt.Sprint(grant["id"])), filepath.Join(root, "revoked")); err != nil {
		t.Fatal(err)
	}
	send(h, Command{Op: "beat"})
	read(h, "revoked")
	if len(d.rooms) != 0 {
		t.Fatal("revoked host retained room")
	}
	after := sock()
	send(after, create)
	read(after, "revoked")
}
