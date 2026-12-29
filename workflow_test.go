package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

func TestConfirmationWireAndDuplicate(t *testing.T) {
	raw := fixture([]byte{21, 1, 3, 1, 2, 3, 4, 5, 26}, 8)
	raw[26] = 2
	raw[len(raw)-3] = checksum(raw[2 : len(raw)-3])
	p, err := DecodeOne(raw)
	if err != nil {
		t.Fatal(err)
	}
	reply := confirmation(p, time.Date(2026, 5, 4, 3, 2, 1, 0, time.UTC))
	q, err := DecodeOne(reply)
	if err != nil || q.Action != 3 || q.Serial != p.Serial || q.Source != p.Target || q.Target != p.Source || len(q.AppData) != 0 {
		t.Fatal("invalid acknowledgement")
	}
	c := &connector{confirmUploads: true, seen: map[string]time.Time{}, events: map[string]time.Time{}}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	_ = b.SetDeadline(time.Now().Add(3 * time.Second))
	done := make(chan error, 1)
	go func() {
		for i := 0; i < 2; i++ {
			if e := c.onPacket(context.Background(), a, p); e != nil {
				done <- e
				return
			}
		}
		done <- nil
	}()
	for i := 0; i < 2; i++ {
		wire := make([]byte, 30)
		if _, err = io.ReadFull(b, wire); err != nil {
			t.Fatal(err)
		}
		if got, e := DecodeOne(wire); e != nil || got.Action != 3 {
			t.Fatal("duplicate not acknowledged")
		}
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if len(c.events) != 1 {
		t.Fatal("duplicate telemetry not suppressed")
	}
}

func TestMultiObjectSystemComponentAndResponse(t *testing.T) {
	for _, kind := range []byte{1, 2, 21} {
		size := map[byte]int{1: 10, 2: 46, 21: 7}[kind]
		app := make([]byte, 2+size*2)
		app[0], app[1] = kind, 2
		for i := 0; i < 2; i++ {
			obj := app[2+i*size : 2+(i+1)*size]
			obj[0] = 1
			copy(obj[size-6:], []byte{1, 2, 3, 4, 5, 26})
			if kind == 2 {
				obj[1] = 2
				obj[2] = 3
				copy(obj[3:7], []byte{4, 3, 2, 1})
				binary.LittleEndian.PutUint16(obj[7:9], 0x1234)
				copy(obj[9:40], []byte("test component"))
			}
		}
		for _, action := range []byte{2, 5} {
			v := map[string]any{}
			addStatus(Packet{Action: action, AppData: app}, v)
			objects, ok := v["status_objects"].([]map[string]any)
			if !ok || len(objects) != 2 {
				t.Fatal("missing objects")
			}
			if kind == 2 && (objects[0]["component_status_raw"] != uint16(0x1234) || objects[0]["component_address_raw_hex"] != "04030201") {
				t.Fatal("component offsets")
			}
			if _, ok := v["component_status_raw"]; ok {
				t.Fatal("multi-object flattened")
			}
		}
		v := map[string]any{}
		addStatus(Packet{Action: 2, AppData: app[:len(app)-1]}, v)
		if len(v) != 0 {
			t.Fatal("truncation decoded")
		}
	}
}
func TestRecoveryAndOutOfOrder(t *testing.T) {
	c := &connector{seen: map[string]time.Time{}, events: map[string]time.Time{}}
	packet := func(bits, second byte) Packet {
		return Packet{Action: 2, AppData: []byte{21, 1, bits, second, 2, 3, 4, 5, 26}, Source: [6]byte{1}, Serial: uint16(second)}
	}
	p := packet(7, 1)
	v := map[string]any{}
	_, ok := c.addRecovery(p, v)
	if !ok || v["transmitter_recovery_known"] != false {
		t.Fatal("first snapshot marked recovery")
	}
	if err := c.accept(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	v = map[string]any{}
	next, ok := c.addRecovery(packet(1, 2), v)
	if !ok || v["transmitter_fire_recovered"] != true || v["transmitter_fault_recovered"] != true {
		t.Fatal("recovery missing")
	}
	c.transmitterStates[sourceID(p.Source)] = next
	for _, second := range []byte{1, 2} {
		v = map[string]any{}
		_, ok = c.addRecovery(packet(7, second), v)
		if ok || v["transmitter_recovery_known"] != false {
			t.Fatal("out of order accepted")
		}
	}
	invalid := packet(1, 3)
	invalid.AppData[7] = 13
	v = map[string]any{}
	if _, ok = c.addRecovery(invalid, v); ok {
		t.Fatal("invalid date accepted")
	}
	if !bytes.Equal(p.AppData, []byte{21, 1, 7, 1, 2, 3, 4, 5, 26}) {
		t.Fatal("raw modified")
	}
}

func TestNoConfirmationLoopOrControl(t *testing.T) {
	c := &connector{confirmUploads: true}
	for _, action := range []byte{3, 6} {
		if err := c.onPacket(context.Background(), nil, Packet{Action: action}); err != nil {
			t.Fatal(err)
		}
	}
	for _, action := range []byte{0, 1, 4, 255} {
		if err := c.onPacket(context.Background(), nil, Packet{Action: action}); err == nil {
			t.Fatal("unexpected command accepted")
		}
	}
}
