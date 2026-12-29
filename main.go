package main

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	sdk "github.com/thingspanel/device-connector-sdk-go"
)

const (
	headLen  = 26
	tailLen  = 3
	maxFrame = headLen + 1 + 1024 + tailLen
)

// Packet preserves the envelope and raw application bytes for replay.
type Packet struct {
	Serial  uint16
	Version [2]byte
	Time    [6]byte
	Source  [6]byte
	Target  [6]byte
	Action  byte
	AppData []byte
	Raw     []byte
}

func checksum(b []byte) byte {
	var n byte
	for _, v := range b {
		n += v
	}
	return n
}

// DecodeOne validates one complete envelope. It does not interpret application data.
func DecodeOne(b []byte) (Packet, error) {
	if len(b) < headLen+1+tailLen {
		return Packet{}, io.ErrUnexpectedEOF
	}
	if b[0] != 0x40 || b[1] != 0x40 {
		return Packet{}, fmt.Errorf("bad start marker")
	}
	n := int(b[24]) | int(b[25])<<8 // length covers application data only
	want := headLen + 1 + n + tailLen
	if want > maxFrame {
		return Packet{}, fmt.Errorf("frame too large: %d", want)
	}
	if len(b) < want {
		return Packet{}, io.ErrUnexpectedEOF
	}
	if len(b) != want {
		return Packet{}, fmt.Errorf("length mismatch: header says %d, got %d", want, len(b))
	}
	if b[want-2] != 0x23 || b[want-1] != 0x23 {
		return Packet{}, fmt.Errorf("bad end marker")
	}
	if checksum(b[2:want-3]) != b[want-3] {
		return Packet{}, fmt.Errorf("checksum mismatch")
	}
	p := Packet{Serial: uint16(b[2]) | uint16(b[3])<<8, Action: b[headLen], AppData: append([]byte(nil), b[headLen+1:headLen+1+n]...), Raw: append([]byte(nil), b...)}
	copy(p.Version[:], b[4:6])
	copy(p.Time[:], b[6:12])
	copy(p.Source[:], b[12:18])
	copy(p.Target[:], b[18:24])
	return p, nil
}

// ReadPackets extracts arbitrary TCP stream chunks using the length in the envelope.
func ReadPackets(r io.Reader, fn func(Packet) error) error {
	br := bufio.NewReaderSize(r, 4096)
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 4096)
	for {
		n, err := br.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
		}
		for {
			if len(buf) < 2 {
				break
			}
			if buf[0] != 0x40 || buf[1] != 0x40 {
				return fmt.Errorf("stream lost frame boundary")
			}
			if len(buf) < headLen {
				break
			}
			ln := int(buf[24]) | int(buf[25])<<8
			total := headLen + 1 + ln + tailLen
			if total > maxFrame {
				return fmt.Errorf("frame too large: %d", total)
			}
			if len(buf) < total {
				break
			}
			p, e := DecodeOne(buf[:total])
			if e != nil {
				return e
			}
			if e = fn(p); e != nil {
				return e
			}
			buf = append(buf[:0], buf[total:]...)
		}
		if err != nil {
			if err == io.EOF && len(buf) == 0 {
				return nil
			}
			if err == io.EOF {
				return io.ErrUnexpectedEOF
			}
			return err
		}
	}
}

type connector struct {
	info     sdk.ConnectorInfo
	platform *sdk.PlatformClient
	mu       sync.Mutex
	seen     map[string]time.Time
	events   map[string]time.Time
}

func (c *connector) FormConfig(context.Context) (sdk.FormConfig, error) {
	return sdk.FormConfig{Schema: map[string]any{"type": "object", "title": "GB/T 26875.3 只读接收", "properties": map[string]any{
		"listen_addr":     map[string]any{"type": "string", "title": "TCP 监听地址", "default": ":9500"},
		"max_frame_bytes": map[string]any{"type": "integer", "title": "最大报文（字节）", "default": maxFrame},
	}}}, nil
}

func (c *connector) ListDevices(_ context.Context, req sdk.DeviceListRequest) (sdk.DeviceListResponse, error) {
	c.mu.Lock()
	ids := make([]string, 0, len(c.seen))
	for id := range c.seen {
		ids = append(ids, id)
	}
	c.mu.Unlock()
	// A source is discoverable only after a valid frame arrives. No fabricated device is advertised.
	sort.Strings(ids)
	all := make([]sdk.DiscoveredDevice, 0, len(ids))
	for _, id := range ids {
		all = append(all, sdk.DiscoveredDevice{DeviceName: "消防传输装置 " + id, DeviceNumber: id, Description: "GB/T 26875.3 envelope; read-only status", ProtocolConfig: `{"read_only":true}`})
	}
	page, size := req.Page, req.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	start := (page - 1) * size
	if start >= len(all) {
		return sdk.DeviceListResponse{Total: len(all), List: []sdk.DiscoveredDevice{}}, nil
	}
	end := start + size
	if end > len(all) {
		end = len(all)
	}
	return sdk.DeviceListResponse{Total: len(all), List: all[start:end]}, nil
}

func sourceID(b [6]byte) string { return strings.ToUpper(hex.EncodeToString(b[:])) }
func dedupKey(p Packet) string {
	return fmt.Sprintf("%s/%d/%x/%x/%d/%x", sourceID(p.Source), p.Serial, p.Time, p.Target, p.Action, p.AppData)
}

func (c *connector) accept(ctx context.Context, p Packet) error {
	id := sourceID(p.Source)
	key := dedupKey(p)
	now := time.Now()
	c.mu.Lock()
	for k, t := range c.seen {
		if now.Sub(t) > 24*time.Hour {
			delete(c.seen, k)
		}
	}
	for k, t := range c.events {
		if now.Sub(t) > 24*time.Hour {
			delete(c.events, k)
		}
	}
	if t, ok := c.events[key]; ok && now.Sub(t) < 24*time.Hour {
		c.mu.Unlock()
		slog.Info("duplicate packet ignored", "source", id, "serial", p.Serial)
		return nil
	}
	c.events[key] = now
	c.seen[id] = now
	c.mu.Unlock()
	values := map[string]any{"source": id, "target": sourceID(p.Target), "serial": p.Serial, "action_code": p.Action, "protocol_major": p.Version[0], "protocol_minor": p.Version[1], "device_time_raw_hex": hex.EncodeToString(p.Time[:]), "app_data_hex": hex.EncodeToString(p.AppData), "read_only": true}
	addStatus(p, values)
	if err := c.publish(ctx, id, values); err != nil {
		c.mu.Lock()
		delete(c.events, key)
		c.mu.Unlock()
		return err
	}
	return nil
}

func (c *connector) publish(ctx context.Context, id string, values map[string]any) error {
	username, password := "", ""
	if c.info.BackendURL != "" {
		raw, err := c.platform.ServiceAccessList(ctx)
		if err != nil {
			return err
		}
		var accesses []struct {
			Devices []struct {
				DeviceNumber string `json:"device_number"`
				Voucher      string `json:"voucher"`
			} `json:"devices"`
		}
		if err = json.Unmarshal(raw, &accesses); err != nil {
			return err
		}
		var d struct {
			Voucher string `json:"voucher"`
		}
		for _, access := range accesses {
			for _, device := range access.Devices {
				if device.DeviceNumber == id {
					if d.Voucher != "" {
						return fmt.Errorf("source bound more than once")
					}
					d.Voucher = device.Voucher
				}
			}
		}
		var v struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err = json.Unmarshal([]byte(d.Voucher), &v); err != nil || v.Username == "" {
			return fmt.Errorf("bound device has no MQTT credentials")
		}
		username, password = v.Username, v.Password
	} else {
		slog.Info("frame received in local replay mode", "device", id, "keys", len(values))
		return nil
	}
	if c.info.MQTTBroker == "" {
		return fmt.Errorf("TP_MQTT_BROKER is not set")
	}
	payload, err := json.Marshal(values)
	if err != nil {
		return err
	}
	opts := mqtt.NewClientOptions().AddBroker(c.info.MQTTBroker).SetClientID("gb26875-" + id).SetUsername(username).SetPassword(password).SetConnectTimeout(5 * time.Second).SetAutoReconnect(false)
	client := mqtt.NewClient(opts)
	tok := client.Connect()
	if !tok.WaitTimeout(8 * time.Second) {
		return fmt.Errorf("MQTT connect timeout")
	}
	if tok.Error() != nil {
		return tok.Error()
	}
	defer client.Disconnect(100)
	t := client.Publish("devices/telemetry", 1, false, payload)
	if !t.WaitTimeout(5 * time.Second) {
		return fmt.Errorf("MQTT publish timeout")
	}
	return t.Error()
}

func (c *connector) serve(ctx context.Context, addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	slog.Info("read-only GB26875 listener started", "addr", addr)
	go func() { <-ctx.Done(); _ = ln.Close() }()
	for {
		conn, e := ln.Accept()
		if e != nil {
			if ctx.Err() != nil {
				return nil
			}
			return e
		}
		go func(conn net.Conn) {
			defer conn.Close()
			_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
			e := ReadPackets(conn, func(p Packet) error { return c.accept(ctx, p) })
			if e != nil {
				slog.Warn("connection ended", "remote", conn.RemoteAddr(), "err", e)
			}
		}(conn)
	}
}

func main() {
	info := sdk.FromEnv()
	if info.ServiceIdentifier == "" || info.InstanceID == "" {
		slog.Error("CONNECTOR_SERVICE_IDENTIFIER and CONNECTOR_INSTANCE_ID are required")
		os.Exit(1)
	}
	addr := strings.TrimSpace(os.Getenv("TCP_LISTEN_ADDR"))
	if addr == "" {
		addr = ":9500"
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	c := &connector{info: info, platform: sdk.NewPlatformClient(info, nil), seen: map[string]time.Time{}, events: map[string]time.Time{}}
	go func() {
		if err := c.serve(ctx, addr); err != nil && ctx.Err() == nil {
			slog.Error("TCP listener stopped", "err", err)
			stop()
		}
	}()
	if err := sdk.NewServer(info, c).Run(ctx); err != nil {
		slog.Error("connector stopped", "err", err)
		os.Exit(1)
	}
}
