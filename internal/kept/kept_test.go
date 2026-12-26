package kept

import (
	"net/http"
	"testing"
)

// A change here is one that devices, browsers and folders of 0.1.4 don't follow.
func TestNothingChanged(t *testing.T) {
	for got, want := range map[string]string{
		Channel: "burrow-v1 ", Account: "burrow-account-v1 ", Scheme: "Burrow ", Tunnel: "burrow-tunnel/1", Direct: "burrow-direct/1 ",
		Host: "burrow", Alive: "burrow app", Pair: "burrow://pair?", Header: "X-Burrow", Database: "burrow.db", Cookie: "burrow_", Remotes: "burrow-remote",
		Stripe: "burrow_account", Setting: "BURROW_", Hidden: ".burrow-",
	} {
		if got != want {
			t.Errorf("%q is %q now", want, got)
		}
	}
	if Cert != "burrow" || Remote != "burrow" {
		t.Error(Cert, Remote)
	}
}

func TestPage(t *testing.T) {
	for _, h := range []string{"X-Netspline", "X-Burrow"} {
		if !Page(http.Header{h: {"1"}}) || Page(http.Header{h: {"0"}}) {
			t.Error(h)
		}
	}
	if Page(http.Header{}) || Page(http.Header{"X-Other": {"1"}}) {
		t.Error("anything counts")
	}
}
