package engine

import (
	"context"
	"net/http"
	"testing"
)

// The typed probe's own transport is made from the same recipe as the shared
// one: no proxy, the same timeouts; the only differences are the skipped check
// for its host names and that it keeps no idle connection.
func TestTypedProbeTransportHasTheSameSettings(t *testing.T) {
	r := newRig(t)
	e := r.e
	shared := e.newTransport(e.dials, nil)
	own := e.newTransport(e.dials, []string{"homeassistant.local"})
	if own.Proxy != nil || shared.Proxy != nil {
		t.Error("a transport has a proxy")
	}
	if own.TLSHandshakeTimeout != shared.TLSHandshakeTimeout || own.ResponseHeaderTimeout != shared.ResponseHeaderTimeout ||
		own.MaxIdleConnsPerHost != shared.MaxIdleConnsPerHost || own.IdleConnTimeout != shared.IdleConnTimeout {
		t.Errorf("timeouts differ: %+v vs %+v", own, shared)
	}
	if !own.DisableKeepAlives || shared.DisableKeepAlives {
		t.Error("only the typed probe's transport keeps no idle connection")
	}
	// the client the probe goes through follows no redirect, typed or not
	req, _ := http.NewRequest("GET", "http://x/", nil)
	if err := e.client.CheckRedirect(req, nil); err != http.ErrUseLastResponse {
		t.Errorf("redirects are followed: %v", err)
	}
	// a finished probe starts nothing new
	ctx := withTypedProbe(context.Background(), []string{"homeassistant.local"})
	tp := ctx.Value(typedProbeKey{}).(*typedProbe)
	tp.end()
	rq, _ := http.NewRequestWithContext(ctx, "GET", "http://homeassistant.local/", nil)
	if _, err := e.client.Do(rq); err == nil {
		t.Error("a request after the probe ended was sent")
	}
}
