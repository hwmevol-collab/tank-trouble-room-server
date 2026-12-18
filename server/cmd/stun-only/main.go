// Dual-stack STUN Binding only. No allocations, credentials, forwarding or TCP.
package main

import (
	"encoding/binary"
	"log"
	"net"
	"net/netip"
	"time"

	"github.com/pion/stun/v3"
)

// Bound memory as well as replies. The two sockets have separate budgets.
type budget struct {
	second int64
	total  int
	counts map[netip.Addr]int
}

func (b *budget) allow(ip netip.Addr, now int64) bool {
	if now != b.second {
		b.second = now
		b.total = 0
		clear(b.counts)
	}
	if ip.Is6() {
		ip = netip.PrefixFrom(ip, 64).Masked().Addr()
	}
	if b.total >= 256 || b.counts[ip] >= 40 {
		return false
	}
	b.total++
	b.counts[ip]++
	return true
}

func reply(packet []byte, from netip.AddrPort) []byte {
	if len(packet) < 20 || len(packet) > 512 || int(binary.BigEndian.Uint16(packet[2:4])) != len(packet)-20 || !stun.IsMessage(packet) {
		return nil
	}
	var req stun.Message
	if stun.Decode(packet, &req) != nil || req.Type != stun.BindingRequest {
		return nil
	}
	if req.Contains(stun.AttrFingerprint) && stun.Fingerprint.Check(&req) != nil {
		return nil
	}
	res, err := stun.Build(stun.NewTransactionIDSetter(req.TransactionID), stun.BindingSuccess,
		&stun.XORMappedAddress{IP: net.IP(from.Addr().AsSlice()), Port: int(from.Port())}, stun.Fingerprint)
	if err != nil {
		return nil
	}
	return res.Raw
}

func serve(conn *net.UDPConn) {
	var buf [513]byte
	b := budget{counts: make(map[netip.Addr]int)}
	for {
		n, from, err := conn.ReadFromUDPAddrPort(buf[:])
		if err != nil {
			log.Fatal(err)
		}
		if from.Port() < 1024 || !from.Addr().IsGlobalUnicast() || !b.allow(from.Addr(), time.Now().Unix()) {
			continue
		}
		if packet := reply(buf[:n], from); packet != nil {
			_, _ = conn.WriteToUDPAddrPort(packet, from)
		}
	}
}
func main() {
	v4, err := net.ListenUDP("udp4", &net.UDPAddr{Port: 3478})
	if err != nil {
		log.Fatal(err)
	}
	v6, err := net.ListenUDP("udp6", &net.UDPAddr{Port: 3478})
	if err != nil {
		log.Fatal(err)
	}
	log.Println("STUN Binding only, udp4+udp6 :3478")
	go serve(v4)
	serve(v6)
}
