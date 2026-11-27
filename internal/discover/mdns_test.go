package discover

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const svcName = "_home-assistant._tcp.local."

func mustName(s string) dnsmessage.Name { return dnsmessage.MustNewName(s) }

type recs struct {
	ptr    string // instance label
	port   uint16
	txt    []string
	noSRV  bool
	noTXT  bool
	target string
	owner  string // owner of SRV/TXT when there is no PTR
}

// reply builds a response like Home Assistant's announcement.
func reply(t testing.TB, r recs, qid uint16) []byte {
	t.Helper()
	label := r.ptr
	if label == "" {
		label = r.owner
	}
	inst := mustName(label + "." + svcName)
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: qid, Response: true, Authoritative: true})
	b.EnableCompression()
	hdr := func(n dnsmessage.Name, typ dnsmessage.Type) dnsmessage.ResourceHeader {
		return dnsmessage.ResourceHeader{Name: n, Type: typ, Class: dnsmessage.ClassINET, TTL: 120}
	}
	if err := b.StartAnswers(); err != nil {
		t.Fatal(err)
	}
	if r.ptr != "" {
		if err := b.PTRResource(hdr(mustName(svcName), dnsmessage.TypePTR), dnsmessage.PTRResource{PTR: inst}); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.StartAdditionals(); err != nil {
		t.Fatal(err)
	}
	target := r.target
	if target == "" {
		target = "ha.local."
	}
	if !r.noSRV {
		if err := b.SRVResource(hdr(inst, dnsmessage.TypeSRV), dnsmessage.SRVResource{Port: r.port, Target: mustName(target)}); err != nil {
			t.Fatal(err)
		}
	}
	if !r.noTXT {
		if err := b.TXTResource(hdr(inst, dnsmessage.TypeTXT), dnsmessage.TXTResource{TXT: r.txt}); err != nil {
			t.Fatal(err)
		}
	}
	out, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestIngestFindsInstance(t *testing.T) {
	c := newCollector()
	c.ingest(net.ParseIP("192.168.1.20"), reply(t, recs{ptr: "Home", port: 8123,
		txt: []string{"version=2026.11.2", "base_url=http://ha.local:8123", "ignored=1"}}, 1))
	got := c.instances()
	if len(got) != 1 || got[0].Name != "Home" || got[0].BaseURL != "http://192.168.1.20:8123" || got[0].Version != "2026.11.2" {
		t.Fatalf("%+v", got)
	}
}

func TestIngestUsesTheSourceAddress(t *testing.T) {
	c := newCollector()
	// an A record or a hostile TXT IP never overrides the packet's source
	c.ingest(net.ParseIP("192.168.1.20"), reply(t, recs{ptr: "Home", port: 8123,
		txt: []string{"internal_url=http://10.9.9.9:8123"}}, 1))
	got := c.instances()
	if len(got) != 1 || got[0].BaseURL != "http://192.168.1.20:8123" {
		t.Fatalf("%+v", got)
	}
}

func TestIngestDropsPublicSource(t *testing.T) {
	c := newCollector()
	c.ingest(net.ParseIP("8.8.8.8"), reply(t, recs{ptr: "Evil", port: 8123}, 1))
	if got := c.instances(); len(got) != 0 {
		t.Fatalf("public source listed: %+v", got)
	}
}

func TestIngestSurvivesBadPackets(t *testing.T) {
	c := newCollector()
	src := net.ParseIP("192.168.1.20")
	good := reply(t, recs{ptr: "Home", port: 8123}, 1)
	loop := append([]byte{0, 1, 0x84, 0, 0, 0, 0, 1, 0, 0, 0, 0}, 0xC0, 0x0C, 0, 12, 0, 1, 0, 0, 0, 1, 0, 2, 0xC0, 0x0C)
	pkts := [][]byte{
		nil, {}, {1, 2, 3}, good[:len(good)/2], loop,
		append([]byte(nil), make([]byte, 9001)...),    // oversized
		append(append([]byte(nil), good...), 1, 2, 3), // trailing junk is fine or ignored, never a crash
	}
	garbage := make([]byte, 600)
	for i := range garbage {
		garbage[i] = byte(i*7 + 3)
	}
	pkts = append(pkts, garbage)
	done := make(chan struct{})
	go func() {
		for _, p := range pkts {
			c.ingest(src, p)
		}
		// a query (not a response) is ignored
		q := append([]byte(nil), good...)
		q[2] &^= 0x80
		c.ingest(src, q)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("hang on a hostile packet")
	}
	for _, in := range c.instances() {
		if in.BaseURL != "http://192.168.1.20:8123" {
			t.Fatalf("unexpected %+v", in)
		}
	}
}

func TestIngestCapsRecordsAndInstances(t *testing.T) {
	c := newCollector()
	for i := 0; i < 500; i++ {
		src := net.IPv4(10, 0, byte(i/200), byte(i%200+1))
		c.ingest(src, reply(t, recs{ptr: strings.Repeat("a", 5) + string(rune('a'+i%26)), port: 8123}, 1))
	}
	if n := len(c.instances()); n > maxInstances {
		t.Fatalf("%d instances", n)
	}
	// 100 PTR records in one packet: at most 64 are looked at
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{Response: true})
	_ = b.StartAnswers()
	for i := 0; i < 100; i++ {
		_ = b.PTRResource(dnsmessage.ResourceHeader{Name: mustName(svcName), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET},
			dnsmessage.PTRResource{PTR: mustName("i" + string(rune('a'+i%26)) + string(rune('a'+i/26)) + "." + svcName)})
	}
	pkt, _ := b.Finish()
	c2 := newCollector()
	c2.ingest(net.ParseIP("192.168.1.2"), pkt)
	if len(c2.entries) > 64 {
		t.Fatalf("%d entries from one packet", len(c2.entries))
	}
}

func TestCandidateAddrs(t *testing.T) {
	ipn := func(s string) net.Addr {
		_, n, _ := net.ParseCIDR(s)
		ip, _, _ := net.ParseCIDR(s)
		n.IP = ip
		return n
	}
	addrs := []net.Addr{ipn("192.168.1.5/24"), ipn("8.8.8.8/24"), ipn("169.254.3.4/16"), ipn("fd00::1/64"), ipn("10.0.0.2/8"), ipn("100.64.0.1/10")}
	got := candidateAddrs(net.FlagUp|net.FlagMulticast, addrs)
	want := []string{"192.168.1.5", "169.254.3.4", "10.0.0.2"}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i].String() != want[i] {
			t.Fatalf("%v", got)
		}
	}
	for _, f := range []net.Flags{0, net.FlagUp, net.FlagUp | net.FlagMulticast | net.FlagLoopback, net.FlagMulticast} {
		if got := candidateAddrs(f, addrs); len(got) != 0 {
			t.Errorf("flags %v: %v", f, got)
		}
	}
}

// ---- over real sockets, on loopback only

type responder struct {
	conn    *net.UDPConn
	mu      sync.Mutex
	sources []*net.UDPAddr
	queries [][]dnsmessage.Question
	handle  func(r *responder, from *net.UDPAddr, qs []dnsmessage.Question)
}

func newResponder(t *testing.T, h func(*responder, *net.UDPAddr, []dnsmessage.Question)) *responder {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	r := &responder{conn: c, handle: h}
	t.Cleanup(func() { c.Close() })
	go func() {
		buf := make([]byte, 2000)
		for {
			n, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			var m dnsmessage.Message
			if m.Unpack(buf[:n]) != nil {
				continue
			}
			r.mu.Lock()
			r.sources = append(r.sources, from)
			r.queries = append(r.queries, m.Questions)
			r.mu.Unlock()
			if r.handle != nil {
				r.handle(r, from, m.Questions)
			}
		}
	}()
	return r
}

func (r *responder) addr() *net.UDPAddr { return r.conn.LocalAddr().(*net.UDPAddr) }

func loopQuerier(dest *net.UDPAddr, ips ...string) *querier {
	var ifs []Iface
	for _, s := range ips {
		ifs = append(ifs, Iface{Name: "lo-" + s, Addrs: []net.IP{net.ParseIP(s)}})
	}
	return &querier{ifaces: func() ([]Iface, error) { return ifs, nil }, dest: dest, resend: 150 * time.Millisecond}
}

func TestBrowseOverSocketsFindsInstanceAndAsksTwice(t *testing.T) {
	r := newResponder(t, func(r *responder, from *net.UDPAddr, qs []dnsmessage.Question) {
		if len(qs) == 1 && qs[0].Type == dnsmessage.TypePTR {
			_, _ = r.conn.WriteToUDP(reply(t, recs{ptr: "Home", port: 8123, txt: []string{"version=2026.11.2"}}, 7), from)
		}
	})
	q := loopQuerier(r.addr(), "127.0.0.1")
	got, err := q.browse(context.Background(), 600*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "Home" || got[0].BaseURL != "http://127.0.0.1:8123" || got[0].Version != "2026.11.2" {
		t.Fatalf("%+v", got)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.queries) < 2 {
		t.Fatalf("asked %d times, want at least 2", len(r.queries))
	}
	for i, qs := range r.queries {
		if qs[0].Name.String() != svcName || qs[0].Type != dnsmessage.TypePTR || qs[0].Class != dnsmessage.ClassINET|0x8000 {
			t.Fatalf("query %d: %+v (want PTR %s IN with the QU bit)", i, qs[0], svcName)
		}
		if r.sources[i].Port == 5353 || r.sources[i].Port == 0 {
			t.Fatalf("query sent from port %d", r.sources[i].Port)
		}
	}
}

func TestBrowseAsksForMissingSRVAndTXT(t *testing.T) {
	r := newResponder(t, func(r *responder, from *net.UDPAddr, qs []dnsmessage.Question) {
		switch qs[0].Type {
		case dnsmessage.TypePTR:
			_, _ = r.conn.WriteToUDP(reply(t, recs{ptr: "Home", noSRV: true, noTXT: true}, 1), from)
		case dnsmessage.TypeSRV:
			_, _ = r.conn.WriteToUDP(reply(t, recs{owner: "Home", port: 8123, txt: []string{"version=1"}}, 1), from)
		}
	})
	q := loopQuerier(r.addr(), "127.0.0.1")
	got, err := q.browse(context.Background(), 700*time.Millisecond)
	if err != nil || len(got) != 1 || got[0].BaseURL != "http://127.0.0.1:8123" || got[0].Version != "1" {
		t.Fatalf("%+v %v", got, err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	asked := false
	for _, qs := range r.queries {
		if qs[0].Type == dnsmessage.TypeSRV && strings.HasPrefix(qs[0].Name.String(), "Home.") {
			asked = true
		}
	}
	if !asked {
		t.Fatal("no follow-up question for SRV/TXT")
	}
}

// needLoopbackAddr skips when the machine cannot bind ip (macOS has only 127.0.0.1 on lo0).
func needLoopbackAddr(t *testing.T, ip string) {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(ip), Port: 0})
	if err != nil {
		t.Skipf("cannot bind %s on this machine (%v); the test needs two loopback addresses", ip, err)
	}
	c.Close()
}

func TestBrowseTwoAdaptersTwoSocketsMergedAndDeduped(t *testing.T) {
	needLoopbackAddr(t, "127.0.0.2")
	r := newResponder(t, func(r *responder, from *net.UDPAddr, qs []dnsmessage.Question) {
		_, _ = r.conn.WriteToUDP(reply(t, recs{ptr: "Home", port: 8123}, 1), from)
	})
	q := loopQuerier(r.addr(), "127.0.0.1", "127.0.0.2")
	got, err := q.browse(context.Background(), 500*time.Millisecond)
	if err != nil || len(got) != 1 {
		t.Fatalf("not deduped: %+v %v", got, err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	seen := map[string]bool{}
	for _, s := range r.sources {
		seen[s.IP.String()] = true
		if s.Port == 5353 {
			t.Fatal("queried from 5353")
		}
	}
	if !seen["127.0.0.1"] || !seen["127.0.0.2"] {
		t.Fatalf("queries came from %v, want both adapters' addresses", seen)
	}
}

func TestBrowseIgnoresGarbageBeforeTheAnswer(t *testing.T) {
	r := newResponder(t, func(r *responder, from *net.UDPAddr, qs []dnsmessage.Question) {
		_, _ = r.conn.WriteToUDP([]byte{1, 2, 3}, from)
		_, _ = r.conn.WriteToUDP(make([]byte, 9500), from)
		_, _ = r.conn.WriteToUDP(append([]byte{0, 1, 0x84, 0, 0, 0, 0, 1, 0, 0, 0, 0}, 0xC0, 0x0C, 0, 12, 0, 1, 0, 0, 0, 1, 0, 2, 0xC0, 0x0C), from)
		_, _ = r.conn.WriteToUDP(reply(t, recs{ptr: "Home", port: 8123}, 1), from)
	})
	q := loopQuerier(r.addr(), "127.0.0.1")
	got, err := q.browse(context.Background(), 500*time.Millisecond)
	if err != nil || len(got) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestBrowseCancelReturnsPromptly(t *testing.T) {
	r := newResponder(t, nil)
	q := loopQuerier(r.addr(), "127.0.0.1", "127.0.0.2")
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	t0 := time.Now()
	got, err := q.browse(ctx, 30*time.Second)
	if err != nil || len(got) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	if d := time.Since(t0); d > time.Second {
		t.Fatalf("took %v after cancel", d)
	}
}

func TestBrowseWithoutAdaptersIsNotAnError(t *testing.T) {
	q := &querier{ifaces: func() ([]Iface, error) { return nil, nil }, dest: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9}}
	got, err := q.browse(context.Background(), 100*time.Millisecond)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("%#v %v", got, err)
	}
}

// macOS refusing the local network shows as "no route to host" on the send.
func TestBrowseEverySendRefusedIsAnError(t *testing.T) {
	q := loopQuerier(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9}, "127.0.0.1")
	q.send = func(*net.UDPConn, []byte, *net.UDPAddr) error {
		return os.NewSyscallError("sendto", syscall.EHOSTUNREACH)
	}
	got, err := q.browse(context.Background(), 200*time.Millisecond)
	if !errors.Is(err, syscall.EHOSTUNREACH) || len(got) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

// E3: one refused adapter and no answer from anywhere is the refusal, whatever
// the other adapters did (sent fine, or failed another way).
func TestE3OneAdapterRefusedAndNoAnswerIsAnError(t *testing.T) {
	q := loopQuerier(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9}, "127.0.0.1", "127.0.0.2", "127.0.0.3")
	q.send = func(c *net.UDPConn, b []byte, d *net.UDPAddr) error {
		switch c.LocalAddr().(*net.UDPAddr).IP.String() {
		case "127.0.0.1":
			return syscall.EHOSTUNREACH
		case "127.0.0.2":
			return syscall.ENETDOWN
		}
		return nil
	}
	got, err := q.browse(context.Background(), 200*time.Millisecond)
	if !errors.Is(err, syscall.EHOSTUNREACH) || len(got) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestBrowseOneAdapterRefusedButAnotherAnsweredIsNotAnError(t *testing.T) {
	r := newResponder(t, func(r *responder, from *net.UDPAddr, qs []dnsmessage.Question) {
		_, _ = r.conn.WriteToUDP(reply(t, recs{ptr: "Home", port: 8123}, 1), from)
	})
	q := loopQuerier(r.addr(), "127.0.0.1", "127.0.0.2")
	q.send = func(c *net.UDPConn, b []byte, d *net.UDPAddr) error {
		if c.LocalAddr().(*net.UDPAddr).IP.String() == "127.0.0.2" {
			return syscall.EHOSTUNREACH
		}
		_, err := c.WriteToUDP(b, d)
		return err
	}
	got, err := q.browse(context.Background(), 500*time.Millisecond)
	if err != nil || len(got) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestBrowseOtherSendErrorsStayQuiet(t *testing.T) {
	q := loopQuerier(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9}, "127.0.0.1")
	q.send = func(*net.UDPConn, []byte, *net.UDPAddr) error { return syscall.ENETDOWN }
	if _, err := q.browse(context.Background(), 200*time.Millisecond); err != nil {
		t.Fatal(err)
	}
}
