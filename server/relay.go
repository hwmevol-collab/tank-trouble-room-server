package main

import (
	"crypto/hmac"
	"crypto/sha1" // TURN REST long-term credential format, not a file checksum
	"encoding/base64"
	"github.com/pion/turn/v4"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

var turnTTL = 2 * time.Hour
var hasTURN bool
var turnRx, turnTx atomic.Int64

type wire struct{ net.PacketConn }

func (w wire) ReadFrom(b []byte) (int, net.Addr, error) {
	n, a, e := w.PacketConn.ReadFrom(b)
	turnRx.Add(int64(n))
	return n, a, e
}
func (w wire) WriteTo(b []byte, a net.Addr) (int, error) {
	n, e := w.PacketConn.WriteTo(b, a)
	turnTx.Add(int64(n))
	return n, e
}
func password(secret, user string) string {
	mac := hmac.New(sha1.New, []byte(secret))
	mac.Write([]byte(user))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}
func setupICE(local string) func() []Msg {
	urls, stun := os.Getenv("TURN_URLS"), os.Getenv("STUN_URL")
	secret := os.Getenv("TURN_SECRET")
	if local != "" {
		ip := net.ParseIP(local)
		if ip.To4() == nil || !ip.IsPrivate() {
			log.Fatal("test relay requires private IPv4")
		}
		secret = randomToken()
		// Local test only: never expose a general-purpose relay. Both candidates
		// may relay to one another on this single address.
		sock, err := net.ListenPacket("udp4", local+":3478")
		if err != nil {
			log.Fatal(err)
		}
		_, err = turn.NewServer(turn.ServerConfig{Realm: "arena.test",
			AuthHandler: func(user, realm string, addr net.Addr) ([]byte, bool) {
				expires, err := strconv.ParseInt(strings.SplitN(user, ":", 2)[0], 10, 64)
				if err != nil || expires < time.Now().Unix() {
					return nil, false
				}
				return turn.GenerateAuthKey(user, realm, password(secret, user)), true
			}, PacketConnConfigs: []turn.PacketConnConfig{{
				PacketConn: wire{sock}, RelayAddressGenerator: &turn.RelayAddressGeneratorPortRange{RelayAddress: ip, Address: local, MinPort: 49170, MaxPort: 49369},
				PermissionHandler: func(_ net.Addr, peer net.IP) bool { return ip.Equal(peer) },
			}}})
		if err != nil {
			log.Fatal(err)
		}
		stun = "stun:" + local + ":3478"
		urls = "turn:" + local + ":3478?transport=udp"
	}
	hasTURN = urls != ""
	if ttl := os.Getenv("TURN_TTL"); ttl != "" {
		t, err := time.ParseDuration(ttl)
		if err != nil || t < time.Minute || t > 12*time.Hour {
			log.Fatal("TURN_TTL must be between 1m and 12h")
		}
		turnTTL = t
	}
	if urls != "" && len(secret) < 24 {
		log.Fatal("TURN_SECRET must be configured")
	}
	return func() []Msg {
		out := []Msg{}
		// Numeric IPv4 and IPv6 STUN endpoints can be advertised separately
		// even when the signalling hostname has only an A record.
		for _, endpoint := range strings.Split(stun, ",") {
			if v := strings.TrimSpace(endpoint); v != "" {
				out = append(out, Msg{"urls": v})
			}
		}
		if urls != "" {
			user := strconv.FormatInt(time.Now().Add(turnTTL).Unix(), 10) + ":" + randomToken()
			out = append(out, Msg{"urls": strings.Split(urls, ","), "username": user, "credential": password(secret, user)})
		}
		return out
	}
}
