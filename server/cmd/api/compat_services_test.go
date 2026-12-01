package main

// Local protocol peers for compatibility tests. No production services or data
// are contacted: PostgreSQL is a fresh cluster; MQTT/SMTP only bind loopback.
import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/mail"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
	"github.com/eclipse/paho.mqtt.golang/packets"
)

func testListen(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener
}

func temporaryPostgres(t *testing.T) string {
	t.Helper()
	for _, tool := range []string{"initdb", "pg_ctl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("compatibility tests require %s on PATH: %v", tool, err)
		}
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", args[0], err, out)
		}
	}
	run("initdb", "-D", dir, "-A", "trust", "-U", "compat", "--no-locale", "-E", "UTF8")
	listener := testListen(t)
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	run("pg_ctl", "-D", dir, "-l", filepath.Join(dir, "postgres.log"), "-o", fmt.Sprintf("-h 127.0.0.1 -p %d -k %s -F", port, dir), "-w", "start")
	t.Cleanup(func() {
		if out, err := exec.Command("pg_ctl", "-D", dir, "-m", "immediate", "-w", "stop").CombinedOutput(); err != nil {
			t.Errorf("stop PostgreSQL: %v %s", err, out)
		}
	})
	return fmt.Sprintf("postgres://compat@127.0.0.1:%d/postgres?sslmode=disable", port)
}

type testMQTTPeer struct {
	conn    net.Conn
	mu      sync.Mutex
	filters []string // protected by broker.mu
}

func (p *testMQTTPeer) send(packet packets.ControlPacket) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	_ = p.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	return packet.Write(p.conn)
}

type testBroker struct {
	mu            sync.Mutex
	peers         map[*testMQTTPeer]struct{}
	url           string
	subscriptions chan string
}

func newTestBroker(t *testing.T) *testBroker {
	t.Helper()
	listener := testListen(t)
	b := &testBroker{peers: make(map[*testMQTTPeer]struct{}), url: "tcp://" + listener.Addr().String(), subscriptions: make(chan string, 64)}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			peer := &testMQTTPeer{conn: conn}
			b.mu.Lock()
			b.peers[peer] = struct{}{}
			b.mu.Unlock()
			wg.Add(1)
			go func() { defer wg.Done(); b.serve(peer) }()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		b.mu.Lock()
		for peer := range b.peers {
			_ = peer.conn.Close()
		}
		b.mu.Unlock()
		wg.Wait()
	})
	return b
}
func mqttMatches(filter, topic string) bool {
	f, p := strings.Split(filter, "/"), strings.Split(topic, "/")
	for i, part := range f {
		if part == "#" {
			return true
		}
		if i >= len(p) || (part != "+" && part != p[i]) {
			return false
		}
	}
	return len(f) == len(p)
}
func (b *testBroker) serve(peer *testMQTTPeer) {
	defer peer.conn.Close()
	defer func() { b.mu.Lock(); delete(b.peers, peer); b.mu.Unlock() }()
	for {
		packet, err := packets.ReadPacket(peer.conn)
		if err != nil {
			return
		}
		switch p := packet.(type) {
		case *packets.ConnectPacket:
			if peer.send(packets.NewControlPacket(packets.Connack)) != nil {
				return
			}
		case *packets.SubscribePacket:
			b.mu.Lock()
			peer.filters = append(peer.filters, p.Topics...)
			b.mu.Unlock()
			ack := packets.NewControlPacket(packets.Suback).(*packets.SubackPacket)
			ack.MessageID = p.MessageID
			ack.ReturnCodes = make([]byte, len(p.Topics))
			if peer.send(ack) != nil {
				return
			}
			for _, topic := range p.Topics {
				b.subscriptions <- topic
			}
		case *packets.PublishPacket:
			if p.Qos == 1 {
				ack := packets.NewControlPacket(packets.Puback).(*packets.PubackPacket)
				ack.MessageID = p.MessageID
				if peer.send(ack) != nil {
					return
				}
			}
			b.mu.Lock()
			var targets []*testMQTTPeer
			for other := range b.peers {
				for _, filter := range other.filters {
					if mqttMatches(filter, p.TopicName) {
						targets = append(targets, other)
						break
					}
				}
			}
			b.mu.Unlock()
			for _, other := range targets {
				outgoing := packets.NewControlPacket(packets.Publish).(*packets.PublishPacket)
				outgoing.TopicName = p.TopicName
				outgoing.Payload = p.Payload
				_ = other.send(outgoing)
			}
		case *packets.PingreqPacket:
			if peer.send(packets.NewControlPacket(packets.Pingresp)) != nil {
				return
			}
		case *packets.DisconnectPacket:
			return
		}
	}
}
func (b *testBroker) waitSubscriptions(t *testing.T) {
	t.Helper()
	remaining := map[string]bool{"smartlock/device/+/otp/request": true, "smartlock/device/+/card/enroll": true, "smartlock/device/+/card/verify": true}
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	for len(remaining) > 0 {
		select {
		case topic := <-b.subscriptions:
			delete(remaining, topic)
		case <-timeout.C:
			t.Fatalf("missing MQTT subscriptions: %v", remaining)
		}
	}
}

type mqttMessage struct{ topic, payload string }

func observeMQTT(t *testing.T, b *testBroker) (paho.Client, <-chan mqttMessage) {
	t.Helper()
	messages := make(chan mqttMessage, 64)
	opts := paho.NewClientOptions().AddBroker(b.url).SetClientID("compat-device")
	client := paho.NewClient(opts)
	waitToken(t, client.Connect())
	waitToken(t, client.Subscribe("smartlock/device/#", 0, func(_ paho.Client, m paho.Message) { messages <- mqttMessage{m.Topic(), string(m.Payload())} }))
	t.Cleanup(func() { client.Disconnect(0) })
	return client, messages
}
func waitToken(t *testing.T, token paho.Token) {
	t.Helper()
	if !token.WaitTimeout(5 * time.Second) {
		t.Fatal("MQTT token timeout")
	}
	if err := token.Error(); err != nil {
		t.Fatal(err)
	}
}
func awaitMQTT(t *testing.T, ch <-chan mqttMessage, topic string) string {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case m := <-ch:
			if m.topic == topic {
				return m.payload
			}
		case <-timer.C:
			t.Fatalf("no MQTT message on %s", topic)
			return ""
		}
	}
}

type deliveredEmail struct{ recipient, subject, body string }
type testSMTP struct {
	address  string
	messages chan deliveredEmail
}

func newTestSMTP(t *testing.T) *testSMTP {
	t.Helper()
	listener := testListen(t)
	smtp := &testSMTP{address: listener.Addr().String(), messages: make(chan deliveredEmail, 32)}
	var mu sync.Mutex
	conns := make(map[net.Conn]struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns[conn] = struct{}{}
			mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer conn.Close()
				defer func() { mu.Lock(); delete(conns, conn); mu.Unlock() }()
				_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
				reply := func(s string) { _, _ = fmt.Fprint(conn, s+"\r\n") }
				reply("220 localhost ESMTP compatibility")
				reader := bufio.NewReader(conn)
				for {
					line, err := reader.ReadString('\n')
					if err != nil {
						return
					}
					switch {
					case strings.HasPrefix(line, "EHLO"):
						reply("250-localhost\r\n250 AUTH PLAIN")
					case strings.HasPrefix(line, "HELO"), strings.HasPrefix(line, "MAIL"), strings.HasPrefix(line, "RCPT"), strings.HasPrefix(line, "RSET"):
						reply("250 OK")
					case strings.HasPrefix(line, "AUTH PLAIN"):
						reply("235 authenticated")
					case strings.HasPrefix(line, "DATA"):
						reply("354 send message")
						var body bytes.Buffer
						for {
							part, err := reader.ReadString('\n')
							if err != nil {
								return
							}
							if part == ".\r\n" {
								break
							}
							body.WriteString(part)
						}
						message, err := mail.ReadMessage(&body)
						if err != nil {
							return
						}
						data, _ := io.ReadAll(message.Body)
						smtp.messages <- deliveredEmail{message.Header.Get("To"), message.Header.Get("Subject"), strings.TrimSpace(string(data))}
						reply("250 queued")
					case strings.HasPrefix(line, "QUIT"):
						reply("221 bye")
						return
					default:
						reply("500 unsupported command")
					}
				}
			}()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		mu.Lock()
		for c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	return smtp
}
func awaitEmail(t *testing.T, s *testSMTP, recipient, code string) {
	t.Helper()
	select {
	case m := <-s.messages:
		if m.recipient != recipient || m.subject != "Compatibility OTP" || m.body != "Your Smart Lock OTP is "+code+". It expires in 5 minutes." {
			t.Fatalf("email differs: %+v", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OTP email was not delivered")
	}
}

func requireNodeReference(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("SMARTLOCK_NODE_REFERENCE_DIR")
	if dir == "" {
		t.Skip("run make test-compat for live Node.js/Go comparisons")
	}
	for _, path := range []string{"src/main.ts", "node_modules/tsx/dist/cli.mjs"} {
		if _, err := os.Stat(filepath.Join(dir, path)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
