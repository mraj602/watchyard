//go:build fakeinbox && peerstest

package peers_test

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/keys"
	"github.com/mraj602/watchyard/internal/link"
	"github.com/mraj602/watchyard/internal/peerlink"
	"github.com/mraj602/watchyard/internal/peers"
)

type nullSender struct{}

func (nullSender) Send(context.Context, any) error { return nil }

// peers.md 8.4: the hub replays a frame whose ack it did not get. With a disk that takes no
// writes (seen.json), the message is still delivered once while the agent runs.
func TestReplayWithUnwritableSeenDeliversOnce(t *testing.T) {
	w := newWorld(t, peers.ModeBypass, peers.ModeBypass)
	w.allow([][]string{{"acc-remote", "acc-personal"}}, nil)
	f := newEnvFix(t)
	for file, k := range map[string]ed25519.PrivateKey{keys.HubPinFile: f.hub, keys.OwnerPinFile: f.owner} {
		if err := keys.SetPin(keys.Path(w.state, file), keys.NewPin(k.Public().(ed25519.PublicKey), keys.PinHand, f.now)); err != nil {
			t.Fatal(err)
		}
	}
	if err := keys.WriteDeviceKeys(w.state, f.gpubox); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(w.state, "peers", "seen.json", "full"), 0o700); err != nil {
		t.Fatal(err)
	}
	var cert keys.CertBody
	raw, _ := f.laptopC.BodyBytes()
	if err := json.Unmarshal(raw, &cert); err != nil {
		t.Fatal(err)
	}
	accounts, err := keys.SignAccounts(keys.NewAccountsBody(cert, []string{"acc-remote"}, f.now), f.owner)
	if err != nil {
		t.Fatal(err)
	}
	e := f.envelope()
	e.From.Account = "acc-remote"
	e.To = peers.EnvTo{Session: "sess-b", Device: "dev_gpubox", Machine: "m_TEST", Account: "acc-personal"}
	e.Exp = w.env().Now().Add(time.Hour).Unix()
	body, _ := json.Marshal(peers.QueuedPeerMsg{V: 1, Doc: f.seal(e, "once", f.laptop), Cert: f.laptopC, Accounts: &accounts})
	r := peerlink.New(w.env(), nil)
	r.Link = nullSender{}
	for i := 0; i < 3; i++ {
		if err := r.Queued(context.Background(), link.TypePeerMsg, 1, body); err != nil {
			t.Fatal(err)
		}
	}
	if !w.b.Wait(1, 2*time.Second) {
		t.Fatal("nothing arrived")
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(w.b.All()); n != 1 {
		t.Errorf("delivered %d times", n)
	}
}
