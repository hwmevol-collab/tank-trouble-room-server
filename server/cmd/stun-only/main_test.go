package main

import (
	"github.com/pion/stun/v3"
	"net/netip"
	"testing"
)

func TestBinding(t *testing.T) {
	for _, addr := range []string{"192.0.2.9:50122", "[2001:db8::32]:32020"} {
		from := netip.MustParseAddrPort(addr)
		q := stun.MustBuild(stun.TransactionID, stun.BindingRequest, stun.Fingerprint)
		var resp stun.Message
		var who stun.XORMappedAddress
		if stun.Decode(reply(q.Raw, from), &resp) != nil || resp.Type != stun.BindingSuccess || resp.TransactionID != q.TransactionID || stun.Fingerprint.Check(&resp) != nil || who.GetFrom(&resp) != nil || who.String() != from.String() {
			t.Fatal(addr)
		}
		q.Raw[len(q.Raw)-1] ^= 1
		if reply(q.Raw, from) != nil || reply(q.Raw[:12], from) != nil || reply(stun.MustBuild(stun.TransactionID, stun.NewType(stun.MethodAllocate, stun.ClassRequest)).Raw, from) != nil {
			t.Fatal("accepted non-binding or invalid message")
		}
		b := budget{counts: make(map[netip.Addr]int)}
		for i := 0; i < 40; i++ {
			if !b.allow(from.Addr(), 1) {
				t.Fatal(i)
			}
		}
		if b.allow(from.Addr(), 1) || !b.allow(from.Addr(), 2) {
			t.Fatal("rate")
		}
	}
}
