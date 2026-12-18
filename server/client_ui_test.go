package main

import (
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opt-in UI integration. No public listener, external ICE servers, persistent
// certificate, account, production config, or change to the release tree.
func TestLoopbackLobbyUI(t *testing.T) {
	out := os.Getenv("TT_UI_OUT")
	if out == "" {
		t.Skip("set TT_UI_OUT, TT_APP and TT_ELECTRON for offline client integration")
	}
	app, electron := os.Getenv("TT_APP"), os.Getenv("TT_ELECTRON")
	if !filepath.IsAbs(app) || !filepath.IsAbs(electron) || !filepath.IsAbs(out) {
		t.Fatal("use absolute paths")
	}
	if _, e := os.Stat(filepath.Join(app, "web", "index.html")); e != nil {
		t.Fatal(e)
	}
	t.Setenv("MAX_RELAYS", "0")
	t.Setenv("MAX_ROOMS", "10")
	t.Setenv("ACCESS_DIR", "")
	before := iceConfig
	defer func() { iceConfig = before }()
	iceConfig = func() []Msg { return []Msg{} }
	d := newDir(22 * time.Second)
	d.policy = loadPolicy()
	mux := http.NewServeMux()
	mux.HandleFunc("/signal", d.serve)
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	endpoint := "wss" + strings.TrimPrefix(srv.URL, "https") + "/signal"
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	tmp := t.TempDir()
	if err := os.CopyFS(tmp, os.DirFS(app)); err != nil {
		t.Fatal(err)
	}
	conf, _ := json.Marshal(map[string]string{"url": endpoint, "pin": string(cert)})
	if err := os.WriteFile(filepath.Join(tmp, "web", "service.json"), conf, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LAB_URL", endpoint)
	t.Setenv("FLEET", "mix")
	if os.Getenv("CONTROL_CHECK") == "1" {
		t.Setenv("MOUSE61", "G1")
	}
	cmd := exec.Command("python", "-X", "utf8", filepath.Join("..", "tests", "mayhem_run.py"), electron, tmp, out, "8", "19", "0", "play")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("local clients: %v (%d log bytes); inspect output directory", err, len(b))
	}
	for _, side := range []string{"H", "G1", "G2", "G3", "G4", "G5", "G6", "G7"} {
		b, err := os.ReadFile(filepath.Join(out, side+"-log"))
		if err != nil || !strings.Contains(string(b), "LIVE [") || !strings.Contains(string(b), "DONE") {
			t.Errorf("%s did not enter live play", side)
		}
	}
	if os.Getenv("CONTROL_CHECK") == "1" {
		t.Setenv("MOUSE61", "G")
		t.Setenv("KEY61", "H")
		for _, game := range []string{"TT1", "TT2", "TT3"} {
			cmd := exec.Command("python", "-X", "utf8", filepath.Join("..", "tests", "paired.py"), electron, tmp, out+game, game, "--seconds", "8")
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s mouse: %v (%d log bytes)", game, err, len(b))
			}
			t.Logf("%s over local TLS", game)
		}
	}
	t.Logf("created=%v joined=%v", d.stats()["created"], d.stats()["joined"])
}
