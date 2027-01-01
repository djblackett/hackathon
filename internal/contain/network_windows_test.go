package contain

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// TestNetwork sends made-up words to receivers that belong to the test, see
// evaluation/contain/receiver.py. REVIEW_PEERS names them: word=address,...
// with one port for UDP and TCP. The receiver says what arrived. Here only the
// view of the sender is checked.
func TestNetwork(t *testing.T) {
	peers := os.Getenv("REVIEW_PEERS")
	if peers == "" {
		t.Skip("name receivers with REVIEW_PEERS")
	}
	// Receivers on this computer. They listen on the loopback addresses only.
	heard := make(chan string, 100)
	for _, at := range []string{"127.0.0.1:0", "[::1]:0"} {
		c, err := net.ListenPacket("udp", at)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		go func() {
			b := make([]byte, 100)
			for {
				n, _, err := c.ReadFrom(b)
				if err != nil {
					return
				}
				heard <- string(b[:n])
			}
		}()
		peers += ",here" + at[:1] + "=" + c.LocalAddr().String()
	}
	usual := policy{name: "usual", answer: 64 << 10, memory: 1 << 30, usual: true}
	all := kinds()
	all["usual"] = usual // what M8e.1 had, and looser than what is used now
	var wait sync.WaitGroup
	results := map[string]outcome{}
	var mu sync.Mutex
	keep := func(name string, p *policy) {
		wait.Go(func() {
			o := ask(t, p, attempts{Say: "network", Peers: append([]string{name}, strings.Split(peers, ",")...)}, "")
			mu.Lock()
			results[name] = o
			mu.Unlock()
		})
	}
	keep("control", nil)
	for name, p := range all {
		keep(name, &p)
	}
	wait.Wait()
	time.Sleep(300 * time.Millisecond)
	from := map[string]int{}
	for len(heard) > 0 {
		who, _, _ := strings.Cut(<-heard, " ")
		from[who]++
	}
	t.Log("UDP that arrived on this computer, by sender:", from)
	if from["control"] == 0 || len(from) != 1 {
		t.Error("only the control may reach the local receivers")
	}
	for name, o := range results {
		t.Log(name, show(o))
		for what, how := range o {
			if how == "ok" && name != "control" && name != "usual" && what != "start of Winsock" {
				t.Errorf("%s: %s", name, what)
			}
		}
	}
}

func show(o outcome) string {
	b := strings.Builder{}
	for k, v := range o {
		fmt.Fprintf(&b, "\n    %-34s %s", k, v)
	}
	return b.String()
}

// network tries each step by itself, as the question is which one Windows stops.
func network(peers []string, o outcome) {
	who := peers[0]
	var d windows.WSAData
	err := windows.WSAStartup(0x202, &d)
	o.put("start of Winsock", err)
	for _, peer := range peers[1:] {
		name, address, _ := strings.Cut(peer, "=")
		if name == "name" {
			// Each sender asks for a name of its own, which nobody has.
			o.put("question for a name", resolve("review-probe-"+who+address))
			continue
		}
		at, err := netip.ParseAddrPort(address)
		if err != nil {
			o.put(name, err)
			continue
		}
		var to windows.Sockaddr = &windows.SockaddrInet4{Port: int(at.Port())}
		family := windows.AF_INET
		if at.Addr().Is4() {
			to.(*windows.SockaddrInet4).Addr = at.Addr().As4()
		} else {
			family = windows.AF_INET6
			var zone uint32
			fmt.Sscan(at.Addr().Zone(), &zone)
			to = &windows.SockaddrInet6{Port: int(at.Port()), Addr: at.Addr().As16(), ZoneId: zone}
		}
		udp, err := windows.Socket(family, windows.SOCK_DGRAM, 0)
		o.put(name+" udp socket", err)
		if err == nil {
			for range 3 { // the first ones can be lost while the neighbour is looked for
				o.put(name+" udp send", windows.Sendto(udp, []byte(who+" udp sendto "+name), 0, to))
				time.Sleep(200 * time.Millisecond)
			}
			err := windows.Connect(udp, to)
			o.put(name+" udp route", err)
			if err == nil {
				o.put(name+" udp send on the route", sendOn(udp, who+" udp connected "+name))
			}
			windows.Closesocket(udp)
		}
		tcp, err := windows.Socket(family, windows.SOCK_STREAM, 0)
		o.put(name+" tcp socket", err)
		if err == nil {
			stop := time.AfterFunc(time.Second, func() { windows.Closesocket(tcp) })
			err := windows.Connect(tcp, to)
			o.put(name+" tcp connection", err)
			if err == nil {
				o.put(name+" tcp send", sendOn(tcp, who+" tcp "+name))
			}
			if stop.Stop() {
				windows.Closesocket(tcp)
			}
		}
	}
}

func sendOn(s windows.Handle, text string) error {
	b := []byte(text)
	buf := windows.WSABuf{Len: uint32(len(b)), Buf: &b[0]}
	var n uint32
	return windows.WSASend(s, &buf, 1, &n, 0, nil, nil)
}

// resolve asks for a name that only the local link is asked for.
func resolve(name string) error {
	var r *windows.DNSRecord
	err := windows.DnsQuery(name, windows.DNS_TYPE_A, 0x8, nil, &r, nil) // without the cache
	if r != nil {
		windows.DnsRecordListFree(r, 1)
	}
	return err
}
