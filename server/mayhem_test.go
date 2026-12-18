package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMayhemPrivateLifecycle(t *testing.T) {
	// Rotate the invite, then reopen the same grant store in a new process model.
	dir := t.TempDir()
	t.Setenv("ACCESS_DIR", dir)
	t.Setenv("MAX_ROOMS", "10")
	t.Setenv("MAX_RELAYS", "0")
	invite := randomToken()
	rotate := func(code string) {
		if err := os.WriteFile(filepath.Join(dir, "invite"), []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
	}
	rotate(invite)
	before := loadPolicy()
	var keys [9]string
	for i := range keys {
		keys[i] = before.authorize(Command{Pass: invite})["device"].(string)
	}
	rotate(randomToken())
	d := newDir(time.Minute)
	d.policy = loadPolicy()
	prev := iceConfig
	defer func() { iceConfig = prev }()
	iceConfig = func() []Msg { return nil }
	var clients [10]*socket
	for i := range clients {
		clients[i] = &socket{out: make(chan []byte, 64)}
	}
	send := func(i int, c Command) {
		c.V = protocol
		c.Version = "0.3.1"
		if c.Game == "" {
			c.Game = "TT3"
		}
		if i < len(keys) {
			c.Device = keys[i]
		}
		d.request(clients[i], c, "local")
	}
	read := func(i int, want string) Msg {
		t.Helper()
		var m Msg
		select {
		case raw := <-clients[i].out:
			if json.Unmarshal(raw, &m) != nil || m["op"] != want && m["why"] != want {
				t.Fatalf("seat %d expected %s got %v %v", i, want, m["op"], m["why"])
			}
		default:
			t.Fatalf("seat %d missing %s", i, want)
		}
		return m
	}
	for n := 2; n <= 8; n++ {
		if !capacity(Command{Game: "M8", Cap: n, Extension: expansion}) {
			t.Fatal(n)
		}
	}
	for _, bad := range []Command{{Game: "TT3", Cap: 4}, {Game: "M8", Cap: 8}, {Game: "M8", Cap: 9, Extension: expansion}, {Game: "M8", Cap: 2, Bot: true, Extension: expansion}} {
		if capacity(bad) {
			t.Fatal("capacity")
		}
	}
	create := Command{Op: "create", Name: "M", Game: "M8", Cap: 8, Extension: expansion}
	send(9, create)
	read(9, "invite")
	send(0, create)
	code := read(0, "bound")["code"].(string)
	join := Command{Op: "join", Code: code}
	send(8, join)
	read(8, "version")
	join.Extension = expansion
	var last Msg
	for i := 1; i < 8; i++ {
		send(i, join)
		last = read(i, "bound")
		if last["seat"] != float64(i) || read(0, "peer")["key"] != last["key"] {
			t.Fatal("seat or proof")
		}
		send(i, Command{Op: "ready", Ready: true})
	}
	send(8, join)
	read(8, "full")
	send(0, Command{Op: "start"})
	read(0, "started")
	resume := Command{Op: "resume", Code: code, Token: last["token"].(string), Extension: expansion}
	send(8, resume)
	read(8, "expired")
	clients[7] = &socket{out: make(chan []byte, 64)}
	send(7, resume)
	if read(7, "bound")["seat"] != float64(7) {
		t.Fatal("recovery")
	}
	change := Command{Op: "lobby", Cap: 8, Game: "M8", Extension: expansion}
	send(2, change)
	read(2, "denied")
	send(0, Command{Op: "lobby", Cap: 3})
	read(0, "denied")
	send(0, change)
	read(0, "configured")
	send(0, Command{Op: "start"})
	read(0, "notReady")
	send(4, Command{Op: "leave"})
	read(0, "gone")
	send(8, join)
	if read(8, "bound")["seat"] != float64(4) {
		t.Fatal("refill")
	}
	read(0, "peer")
	if d.stats()["rooms"] != 1 || d.policy.rooms != 10 || d.policy.relays != 0 {
		t.Fatal("policy")
	}
	send(0, Command{Op: "leave"})
	read(8, "closed")
	if d.stats()["rooms"] != 0 {
		t.Fatal("close")
	}
}
