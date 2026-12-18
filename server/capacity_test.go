package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Exercise the live WSS-compatible message handler with all ten rooms held
// open at once. No production address, key, or TURN server is involved.
func TestTenSimultaneousRooms(t *testing.T) { runTen(t, false) }
func TestTenEightSeatRooms(t *testing.T)    { runTen(t, true) }
func runTen(t *testing.T, eight bool) {
	previous := iceConfig
	iceConfig = func() []Msg { return nil }
	defer func() { iceConfig = previous }()
	dir := newDir(30 * time.Second)
	dir.policy.rooms = 10
	dir.policy.relays = 0
	server := httptest.NewServer(http.HandlerFunc(dir.serve))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var sockets []*websocket.Conn
	defer func() {
		for _, c := range sockets {
			c.CloseNow()
		}
	}()
	dial := func() *websocket.Conn {
		c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://arena.local"},
			// Mirror the local trusted reverse proxy: eight simulated sources on a documentation subnet.
			"X-Real-IP": {fmt.Sprintf("192.0.2.%d", 1+len(sockets)%8)}}})
		if err != nil {
			t.Fatal(err)
		}
		sockets = append(sockets, c)
		return c
	}
	send := func(c *websocket.Conn, body Msg) {
		body["v"] = protocol
		body["version"] = "0.3.1"
		body["game"] = "TT3"
		if eight {
			body["extension"] = expansion
			if body["op"] == "create" {
				body["game"] = "M8"
				body["cap"] = 8
			}
		}
		b, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		if e = c.Write(ctx, websocket.MessageText, b); e != nil {
			t.Fatal(e)
		}
	}
	read := func(c *websocket.Conn, want string) Msg {
		_, b, e := c.Read(ctx)
		if e != nil {
			t.Fatal(e)
		}
		var m Msg
		if json.Unmarshal(b, &m) != nil || (m["op"] != want && m["why"] != want) {
			t.Fatalf("expected %s got %v/%v", want, m["op"], m["why"])
		}
		return m
	}
	codes := map[string]bool{}
	var roomCodes []string
	for i := 0; i < 10; i++ {
		h, g := dial(), dial()
		send(h, Msg{"op": "create", "name": "test", "cap": 2})
		bound := read(h, "bound")
		if bound["lounge"] != true {
			t.Fatal("missing lobby capability")
		}
		code := bound["code"].(string)
		if codes[code] || len(code) != 6 {
			t.Fatal("invalid room number")
		}
		codes[code] = true
		roomCodes = append(roomCodes, code)
		send(g, Msg{"op": "join", "code": code})
		guest := read(g, "bound")
		if read(h, "peer")["key"] != guest["key"] {
			t.Fatal("wrong peer")
		}
		send(g, Msg{"op": "ready", "ready": true})
		send(g, Msg{"op": "beat"})
		read(g, "alive")
	}
	if eight {
		for i := 0; i < 10; i++ {
			h := sockets[2*i]
			// Reuse the same live host sockets, not simulated Directory calls.
			for j := 2; j < 8; j++ {
				guest := dial()
				send(guest, Msg{"op": "join", "code": roomCodes[i]})
				bound := read(guest, "bound")
				peer := read(h, "peer")
				if bound["seat"] != float64(j) || bound["key"] != peer["key"] {
					t.Fatal("binding")
				}
				link := peer["link"]
				send(h, Msg{"op": "signal", "to": link, "data": Msg{"sdp": Msg{"type": "offer", "sdp": "v=0"}}})
				if read(guest, "signal")["link"] != link {
					t.Fatal("offer routing")
				}
				send(guest, Msg{"op": "signal", "link": link, "data": Msg{"sdp": Msg{"type": "answer", "sdp": "v=0"}}})
				if read(h, "signal")["link"] != link {
					t.Fatal("answer routing")
				}
				send(guest, Msg{"op": "ready", "ready": true})
				send(guest, Msg{"op": "beat"})
				read(guest, "alive")
			}
		}
		if len(sockets) != 80 || dir.stats()["rooms"] != 10 {
			t.Fatal("capacity")
		}
	}
	extra := dial()
	send(extra, Msg{"op": "create", "name": "excess", "cap": 2})
	read(extra, "capacity")
	if eight {
		send(extra, Msg{"op": "join", "code": roomCodes[0]})
		read(extra, "full")
	}
	for i := 0; i < 20; i += 2 {
		send(sockets[i], Msg{"op": "start"})
		read(sockets[i], "started")
	}
	if eight {
		for i := 0; i < 10; i++ {
			send(sockets[2*i], Msg{"op": "leave"})
			read(sockets[2*i+1], "closed")
			for j := 0; j < 6; j++ {
				read(sockets[20+i*6+j], "closed")
			}
		}
		if dir.stats()["rooms"] != 0 {
			t.Fatal("rooms leaked")
		}
		t.Log("10x8 seats started; 60 offer/answer pairs; capacity, full, cleanup OK")
		return
	}
	// An unauthorised guest cannot end the match. Rooms must keep the
	// original seat keys, but a second start requires fresh readiness.
	h, g := sockets[0], sockets[1]
	send(g, Msg{"op": "lobby", "cap": 3})
	read(g, "denied")
	send(h, Msg{"op": "lobby", "cap": 3, "bot": true})
	read(h, "denied")
	send(h, Msg{"op": "lobby", "cap": 3})
	read(h, "configured")
	send(h, Msg{"op": "start"})
	read(h, "notReady")
	send(g, Msg{"op": "ready", "ready": true})
	send(g, Msg{"op": "beat"})
	read(g, "alive")
	send(h, Msg{"op": "start"})
	read(h, "started")
	send(h, Msg{"op": "lobby", "cap": 2, "bot": true})
	read(h, "configured")
	if dir.stats()["rooms"] != 10 {
		t.Fatal("lost an existing room")
	}
	for i := 0; i < 20; i += 2 {
		send(sockets[i], Msg{"op": "leave"})
		read(sockets[i+1], "closed")
	}
	if dir.stats()["rooms"] != 0 {
		t.Fatal("rooms leaked")
	}
}
