package main

import "testing"

func TestStunOnly(t *testing.T) {
	old := hasTURN
	defer func() { hasTURN = old }()
	t.Setenv("TURN_URLS", "")
	t.Setenv("STUN_URL", "stun:192.0.2.8:3478,stun:[2001:db8::9]:3478")
	v := setupICE("")()
	if hasTURN || len(v) != 2 || len(v[0]) != 1 || len(v[1]) != 1 || v[0]["urls"] != "stun:192.0.2.8:3478" || v[1]["urls"] != "stun:[2001:db8::9]:3478" {
		t.Fatal("STUN-only configuration")
	}
}
