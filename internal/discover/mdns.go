package discover

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"

	"github.com/plainhome/ai-connector/internal/api"
)

// What goes on the wire. For every adapter that is up, multicast-capable, not
// loopback, and every private or link-local IPv4 address on it, one UDP socket
// is bound to THAT address with an ephemeral port (never 5353, no multicast
// group membership). From it, a PTR question for _home-assistant._tcp.local
// (class IN with the QU bit) is sent to 224.0.0.251:5353 with that adapter
// selected for multicast sending, at 0 s and again after one second. Because
// the query comes from a port other than 5353 it is a "legacy unicast" query
// (RFC 6762 section 6.7): responders answer by unicast to our address and
// port, which a default Windows firewall lets through as the reply to our own
// send, so no inbound rule is needed. Replies are read on the same socket for
// the whole wait. A reply that has the PTR but lacks the SRV or TXT record
// is followed by one question for them, same socket, same destination.

const (
	maxPacket   = 9000
	maxRecords  = 64
	mdnsService = "_home-assistant._tcp.local."
	quBit       = 0x8000
)

var mdnsDest = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

// Iface is an adapter with the addresses worth querying from.
type Iface struct {
	Name  string
	Index int // for selecting the multicast egress; 0 = leave to the OS
	Addrs []net.IP
}

type querier struct {
	ifaces func() ([]Iface, error)
	dest   *net.UDPAddr
	resend time.Duration
	// send writes one packet; nil means conn.WriteToUDP (tests replace it)
	send func(conn *net.UDPConn, pkt []byte, to *net.UDPAddr) error
}

func defaultQuerier() *querier {
	return &querier{ifaces: systemIfaces, dest: mdnsDest, resend: time.Second}
}

// candidateAddrs returns the private or link-local IPv4 addresses of an
// adapter that is up, multicast-capable and not loopback.
func candidateAddrs(flags net.Flags, addrs []net.Addr) []net.IP {
	if flags&net.FlagUp == 0 || flags&net.FlagMulticast == 0 || flags&net.FlagLoopback != 0 {
		return nil
	}
	var out []net.IP
	for _, a := range addrs {
		var ip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if v4 := ip.To4(); v4 != nil && (v4.IsPrivate() || v4.IsLinkLocalUnicast()) {
			out = append(out, v4)
		}
	}
	return out
}

func systemIfaces() ([]Iface, error) {
	all, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []Iface
	for _, ifi := range all {
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
		if ips := candidateAddrs(ifi.Flags, addrs); len(ips) > 0 {
			out = append(out, Iface{Name: ifi.Name, Index: ifi.Index, Addrs: ips})
		}
	}
	return out, nil
}

func queryPacket(questions ...dnsmessage.Question) []byte {
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: uint16(time.Now().UnixNano())&0x7fff | 1})
	if b.StartQuestions() != nil {
		return nil
	}
	for _, q := range questions {
		if b.Question(q) != nil {
			return nil
		}
	}
	out, err := b.Finish()
	if err != nil {
		return nil
	}
	return out
}

func ptrQuery() []byte {
	return queryPacket(dnsmessage.Question{Name: dnsmessage.MustNewName(mdnsService), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET | quBit})
}

func detailQuery(instance string) []byte {
	n, err := dnsmessage.NewName(instance)
	if err != nil {
		return nil
	}
	return queryPacket(
		dnsmessage.Question{Name: n, Type: dnsmessage.TypeSRV, Class: dnsmessage.ClassINET | quBit},
		dnsmessage.Question{Name: n, Type: dnsmessage.TypeTXT, Class: dnsmessage.ClassINET | quBit})
}

// browse asks on every adapter and returns what answered within wait.
func (q *querier) browse(ctx context.Context, wait time.Duration) ([]api.Instance, error) {
	ifs, err := q.ifaces()
	if err != nil {
		return []api.Instance{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	col := newCollector()
	var wg sync.WaitGroup
	var adapters, refused atomic.Int32
	for _, ifc := range ifs {
		for _, ip := range ifc.Addrs {
			wg.Add(1)
			adapters.Add(1)
			go func() {
				defer wg.Done()
				if q.queryOn(ctx, col, ifc, ip) {
					refused.Add(1)
				}
			}()
		}
	}
	wg.Wait()
	found := col.instances()
	if adapters.Load() > 0 && refused.Load() > 0 && len(found) == 0 {
		// At least one adapter's sends failed with "no route to host" and no
		// adapter got any answer (an adapter that could not open a socket or
		// failed another way does not hide it): on macOS that is the Local Network permission. The caller
		// decides what it means on its system.
		return found, fmt.Errorf("mdns: every adapter refused the query: %w", syscall.EHOSTUNREACH)
	}
	return found, nil
}

// queryOn reports true when every send on this adapter failed with "no route
// to host" (and at least one was tried).
func (q *querier) queryOn(ctx context.Context, col *collector, ifc Iface, local net.IP) (refused bool) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: local, Port: 0})
	if err != nil {
		return false // this adapter cannot be used; the others still can
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() }) // unblocks the read at once
	defer stop()
	defer conn.Close()
	if q.dest.IP.IsMulticast() {
		pc := ipv4.NewPacketConn(conn)
		if ifc.Index > 0 {
			if ifi, err := net.InterfaceByIndex(ifc.Index); err == nil {
				_ = pc.SetMulticastInterface(ifi)
			}
		}
		_ = pc.SetMulticastTTL(255)
	}
	var sentOK, noRoute atomic.Bool
	defer func() { refused = noRoute.Load() && !sentOK.Load() }()
	send := func(pkt []byte) {
		if pkt == nil {
			return
		}
		var err error
		if q.send != nil {
			err = q.send(conn, pkt, q.dest)
		} else {
			_, err = conn.WriteToUDP(pkt, q.dest)
		}
		switch {
		case err == nil:
			sentOK.Store(true)
		case errors.Is(err, syscall.EHOSTUNREACH):
			noRoute.Store(true)
		}
	}
	send(ptrQuery())
	go func() {
		select {
		case <-time.After(q.resend):
			send(ptrQuery())
		case <-ctx.Done():
		}
	}()
	readLoop(conn, func(from net.IP, pkt []byte) {
		for _, inst := range col.ingest(from, pkt) {
			send(detailQuery(inst))
		}
	})
	return
}

// udpReader is what readLoop needs of a socket (a fake one in the tests).
type udpReader interface {
	ReadFromUDP(b []byte) (int, *net.UDPAddr, error)
}

// isTooLong reports the "message too long" error of a read: on Windows a datagram
// larger than the buffer is returned together with WSAEMSGSIZE (Go's net docs), on
// other systems it is cut silently.
func isTooLong(err error) bool {
	var en syscall.Errno
	if !errors.As(err, &en) {
		return false
	}
	const wsaEMSGSIZE = 10040
	return en == syscall.EMSGSIZE || uintptr(en) == wsaEMSGSIZE
}

// readLoop hands every whole datagram to handle until the socket fails for good. A
// datagram that was too long for the buffer is dropped and the loop goes on: one
// oversized packet from anyone on the network must not end the search.
func readLoop(conn udpReader, handle func(from net.IP, pkt []byte)) {
	buf := make([]byte, maxPacket+1)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			if isTooLong(err) {
				continue
			}
			return
		}
		if n > maxPacket || from == nil {
			continue
		}
		handle(from.IP, buf[:n])
	}
}

// ---------------------------------------------------------------- collecting

type entry struct {
	fqdn     string // the instance name as announced
	a        Announcement
	srv, txt bool
	asked    bool
}

// collector turns reply packets into announcements. The address of an
// announcement is always the packet's source address.
type collector struct {
	mu      sync.Mutex
	entries map[string]*entry
}

func newCollector() *collector { return &collector{entries: map[string]*entry{}} }

var wantedTXT = map[string]bool{"internal_url": true, "base_url": true, "version": true, "landingpage": true, "uuid": true}

// ingest parses one packet (strictly, with hard bounds) and returns the
// instances for which a follow-up question for SRV/TXT should be sent.
func (c *collector) ingest(src net.IP, pkt []byte) (ask []string) {
	if len(pkt) < 12 || len(pkt) > maxPacket || src == nil {
		return nil
	}
	var p dnsmessage.Parser
	h, err := p.Start(pkt)
	if err != nil || !h.Response || p.SkipAllQuestions() != nil {
		return nil
	}
	var (
		ptrs []string
		srvs = map[string]dnsmessage.SRVResource{}
		txts = map[string][]string{}
	)
	budget := maxRecords
	handle := func(rh dnsmessage.ResourceHeader, skip func() error) {
		budget--
		switch {
		case rh.Class&^quBit != dnsmessage.ClassINET:
			_ = skip()
		case rh.Type == dnsmessage.TypePTR && strings.EqualFold(rh.Name.String(), mdnsService):
			if r, err := p.PTRResource(); err == nil {
				ptrs = append(ptrs, r.PTR.String())
			}
		case rh.Type == dnsmessage.TypeSRV:
			if r, err := p.SRVResource(); err == nil {
				srvs[strings.ToLower(rh.Name.String())] = r
			}
		case rh.Type == dnsmessage.TypeTXT:
			if r, err := p.TXTResource(); err == nil {
				txts[strings.ToLower(rh.Name.String())] = r.TXT
			}
		default:
			_ = skip()
		}
	}
	for budget > 0 {
		rh, err := p.AnswerHeader()
		if err != nil {
			break
		}
		handle(rh, p.SkipAnswer)
	}
	// With the record limit reached inside the answer section the parser cannot move on
	// (and nothing more is wanted): use what was read. Otherwise a packet with 64 or
	// more answers was thrown away whole.
	if budget > 0 && p.SkipAllAuthorities() != nil {
		return nil
	}
	for budget > 0 {
		rh, err := p.AdditionalHeader()
		if err != nil {
			break
		}
		handle(rh, p.SkipAdditional)
	}

	ip := src
	if v4 := src.To4(); v4 != nil {
		ip = v4
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, inst := range ptrs {
		key := ip.String() + "|" + strings.ToLower(inst)
		if _, ok := c.entries[key]; !ok && len(c.entries) < maxAnnounced {
			name := strings.TrimSuffix(inst, ".")
			name = strings.TrimSuffix(name, "."+strings.TrimSuffix(mdnsService, "."))
			c.entries[key] = &entry{fqdn: inst, a: Announcement{Name: name, IPs: []net.IP{ip}, TXT: map[string]string{}}}
		}
	}
	for key, e := range c.entries {
		if !strings.HasPrefix(key, ip.String()+"|") {
			continue
		}
		l := strings.ToLower(e.fqdn)
		if r, ok := srvs[l]; ok && r.Port != 0 {
			e.a.Port, e.a.Host, e.srv = int(r.Port), r.Target.String(), true
		}
		if t, ok := txts[l]; ok {
			e.txt = true
			for _, kv := range t {
				if k, v, found := strings.Cut(kv, "="); found && wantedTXT[strings.ToLower(k)] {
					e.a.TXT[strings.ToLower(k)] = v
				}
			}
		}
		if (!e.srv || !e.txt) && !e.asked {
			e.asked = true
			ask = append(ask, e.fqdn)
		}
	}
	return ask
}

// instances applies the same rules as ever: the address is the source address
// and must be private or link-local; public ones are dropped; caps apply.
func (c *collector) instances() []api.Instance {
	c.mu.Lock()
	defer c.mu.Unlock()
	var list []api.Instance
	for _, e := range c.entries {
		if in, ok := FromAnnouncement(e.a); ok {
			list = append(list, in)
		}
	}
	return Dedupe(list)
}
