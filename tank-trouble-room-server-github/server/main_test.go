package main

import (
	"context"
	"encoding/json"
	"github.com/coder/websocket"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDirectory(t *testing.T) {
	iceConfig = func() []Msg { return nil }
	dir := newDir(22 * time.Second)
	srv := httptest.NewServer(http.HandlerFunc(dir.serve))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dial := func() *websocket.Conn {
		c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://arena.local"}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.CloseNow() })
		return c
	}
	send := func(c *websocket.Conn, m Msg) {
		t.Helper()
		m["game"] = "TT3"
		m["version"] = "0.3.1"
		if m["v"] == nil {
			m["v"] = protocol
		}
		b, _ := json.Marshal(m)
		if err := c.Write(ctx, websocket.MessageText, b); err != nil {
			t.Fatal(err)
		}
	}
	read := func(c *websocket.Conn, want string) Msg {
		t.Helper()
		_, b, err := c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var m Msg
		if json.Unmarshal(b, &m) != nil || m["op"] != want && m["why"] != want {
			t.Fatalf("expected %s, got %s/%s", want, m["op"], m["why"])
		}
		return m
	}
	h, g, x := dial(), dial(), dial()
	send(x, Msg{"op": "join", "code": "000000"})
	read(x, "missing")
	send(h, Msg{"op": "create", "cap": 2, "name": "test", "v": 2})
	read(h, "version")
	send(h, Msg{"op": "create", "cap": 2, "name": "test"})
	host := read(h, "bound")
	code := host["code"].(string)
	if len(code) != 6 {
		t.Fatal("code")
	}
	send(g, Msg{"op": "join", "code": code})
	guest := read(g, "bound")
	if read(h, "peer")["key"] != guest["key"] || guest["key"] == guest["token"] || host["token"] == guest["token"] {
		t.Fatal("identity")
	}
	send(x, Msg{"op": "join", "code": code})
	read(x, "full")
	send(x, Msg{"op": "resume", "code": code, "token": code})
	read(x, "expired")
	send(h, Msg{"op": "start"})
	read(h, "notReady")
	send(g, Msg{"op": "ready", "ready": true})
	send(g, Msg{"op": "beat"})
	read(g, "alive")
	send(h, Msg{"op": "start"})
	read(h, "started")
	send(x, Msg{"op": "join", "code": code})
	read(x, "started")
	send(x, Msg{"op": "resume", "token": guest["token"], "code": code})
	if read(x, "bound")["seat"] != guest["seat"] {
		t.Fatal("seat")
	}
	read(g, "replaced")
	send(g, Msg{"op": "resume", "code": code, "token": guest["token"]})
	dir.Lock()
	hasTURN = true
	dir.rooms[code].nextICE = time.Now().Add(-time.Second)
	dir.Unlock()
	send(h, Msg{"op": "beat"})
	read(x, "ice")
	read(h, "ice")
	read(h, "alive")
	dir.Lock()
	hasTURN = false
	dir.Unlock()
	if dir.stats()["renewals"] != 1 {
		t.Fatal("renewal")
	}
	send(x, Msg{"op": "redial"})
	link := read(x, "dial")
	if link["key"] == guest["key"] || link["link"] == guest["link"] {
		t.Fatal("stale")
	}
	read(h, "peer")
	send(x, Msg{"op": "signal", "link": link["link"], "data": Msg{"sdp": Msg{"type": "answer", "sdp": "v=0"}}})
	read(h, "signal")
	send(x, Msg{"op": "signal", "link": link["link"], "data": Msg{"sdp": Msg{"type": "offer", "sdp": "v=0"}}})
	send(x, Msg{"op": "beat"})
	read(x, "alive")
	send(h, Msg{"op": "beat"})
	read(h, "alive")
	send(h, Msg{"op": "leave"})
	read(x, "closed")
	if dir.stats()["rooms"] != 0 {
		t.Fatal("room leak")
	}
	y := dial()
	send(y, Msg{"op": "create", "cap": 3, "name": "expires"})
	read(y, "bound")
	dir.expire(time.Now().Add(time.Minute))
	read(y, "expired")
	if dir.stats()["rooms"] != 0 {
		t.Fatal("expiry")
	}
}
func TestCodeAndAdmission(t *testing.T) {
	iceConfig = func() []Msg { return nil }
	d := newDir(time.Minute)
	for i := 0; i < 5000; i++ {
		k := d.code()
		if len(k) != 6 || d.rooms[k] != nil {
			t.Fatal(i)
		}
		d.rooms[k] = &Room{}
	}
	d = newDir(time.Minute)
	c := &socket{out: make(chan []byte, 64)}
	for i := 0; i < 46; i++ {
		d.request(c, Command{Op: "join", Game: "TT3", V: protocol, Version: "0.3.1"}, "ip")
	}
	for i := 0; i < 45; i++ {
		<-c.out
	}
	if !strings.Contains(string(<-c.out), "busy") {
		t.Fatal("quota")
	}
}
