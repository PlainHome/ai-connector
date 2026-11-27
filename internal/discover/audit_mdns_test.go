package discover

import (
	"net"
	"strings"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

// packetWithAnswers builds a response whose answer section holds n PTR records
// for the service, the first one for the instance "Home", the others for other
// names, and nothing after the answers.
func packetWithAnswers(t *testing.T, n int) []byte {
	t.Helper()
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{Response: true, Authoritative: true})
	if err := b.StartAnswers(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		label := "Home"
		if i > 0 {
			label = "other" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		}
		err := b.PTRResource(
			dnsmessage.ResourceHeader{Name: mustName(svcName), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET, TTL: 120},
			dnsmessage.PTRResource{PTR: mustName(label + "." + svcName)})
		if err != nil {
			t.Fatal(err)
		}
	}
	pkt, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return pkt
}

// Audit MED-09 (true: after the answer loop stops at the record limit, the parser is
// still inside the answer section, SkipAllAuthorities fails with ErrNotStarted and
// ingest returned before it used the records it had read). A packet with more
// answers than the limit must still give what was read, and never more than the limit.
func TestIngestKeepsTheRecordsReadWhenThereAreMoreThanTheLimit(t *testing.T) {
	for _, n := range []int{maxRecords, maxRecords + 1, maxRecords + 40} {
		c := newCollector()
		ask := c.ingest(net.ParseIP("192.168.1.20"), packetWithAnswers(t, n))
		if len(c.entries) == 0 {
			t.Errorf("%d answers: everything that was read was thrown away", n)
			continue
		}
		if len(c.entries) > maxRecords {
			t.Errorf("%d answers: %d entries, more than the limit of %d", n, len(c.entries), maxRecords)
		}
		found := false
		for _, e := range c.entries {
			if e.a.Name == "Home" {
				found = true
			}
		}
		if !found {
			t.Errorf("%d answers: the first answer (Home) was not kept", n)
		}
		if !contains(ask, "Home."+svcName) {
			t.Errorf("%d answers: no follow-up question for Home (%v)", n, ask)
		}
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// Guard (passes today): below the limit nothing changes.
func TestIngestBelowTheLimitIsUnchanged(t *testing.T) {
	c := newCollector()
	c.ingest(net.ParseIP("192.168.1.20"), packetWithAnswers(t, 10))
	if len(c.entries) != 10 {
		t.Fatalf("%d entries from 10 answers", len(c.entries))
	}
}
