package main

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

func fixture(app []byte, serial byte) []byte {
	b := make([]byte, headLen+1+len(app)+tailLen)
	b[0], b[1] = 0x40, 0x40
	b[2] = serial
	b[4], b[5] = 1, 1
	for i := 12; i < 18; i++ {
		b[i] = byte(i)
	}
	for i := 18; i < 24; i++ {
		b[i] = byte(i)
	}
	b[headLen] = 0x01
	b[24] = byte(len(app))
	b[25] = byte(len(app) >> 8)
	copy(b[headLen+1:], app)
	b[len(b)-2], b[len(b)-1] = 0x23, 0x23
	b[len(b)-3] = checksum(b[2 : len(b)-3])
	return b
}

func TestDecodeOneAndStreamFragmentation(t *testing.T) {
	a, b := fixture([]byte{0x01, 0x02}, 4), fixture([]byte{0x99}, 5)
	p, err := DecodeOne(a)
	if err != nil {
		t.Fatal(err)
	}
	if p.Serial != 4 || !bytes.Equal(p.AppData, []byte{1, 2}) {
		t.Fatalf("unexpected packet %#v", p)
	}
	stream := append(append([]byte{}, a...), b...)
	sizes := []int{1, 3, 7, 2, 19, 100}
	r := &chunkReader{data: stream, sizes: sizes}
	n := 0
	err = ReadPackets(r, func(Packet) error { n++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("got %d frames", n)
	}
}
func TestDecodeRejectsCorruptionAndTruncation(t *testing.T) {
	b := fixture([]byte{1, 2, 3}, 7)
	bad := append([]byte(nil), b...)
	bad[headLen] ^= 1
	if _, err := DecodeOne(bad); err == nil {
		t.Fatal("expected checksum error")
	}
	bad = append([]byte(nil), b...)
	bad[len(bad)-1] = 0
	if _, err := DecodeOne(bad); err == nil {
		t.Fatal("expected end marker error")
	}
	if _, err := DecodeOne(b[:len(b)-1]); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("want EOF, got %v", err)
	}
}
func TestReadPacketsRejectsBadBoundaryAndOversize(t *testing.T) {
	if err := ReadPackets(bytes.NewReader([]byte{0, 0}), func(Packet) error { return nil }); err == nil {
		t.Fatal("expected bad boundary")
	}
	b := make([]byte, headLen)
	b[0], b[1] = 0x40, 0x40
	b[24], b[25] = 0xff, 0xff
	if err := ReadPackets(bytes.NewReader(b), func(Packet) error { return nil }); err == nil {
		t.Fatal("expected size error")
	}
}

type chunkReader struct {
	data  []byte
	sizes []int
	i     int
}

func (r *chunkReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := len(p)
	if r.i < len(r.sizes) && r.sizes[r.i] < n {
		n = r.sizes[r.i]
	}
	r.i++
	if n > len(r.data) {
		n = len(r.data)
	}
	copy(p, r.data[:n])
	r.data = r.data[n:]
	return n, nil
}

func TestStatusAndEnvelopeLimits(t *testing.T) {
	for _, item := range []struct {
		state       byte
		fire, fault bool
	}{{1, false, false}, {3, true, false}, {5, false, true}, {7, true, true}} {
		fields := map[string]any{}
		addStatus(Packet{Action: 2, AppData: []byte{21, 1, item.state, 1, 2, 3, 4, 5, 6}}, fields)
		if fields["transmitter_fire"] != item.fire || fields["transmitter_fault"] != item.fault {
			t.Fatal(fields)
		}
	}
	for _, app := range [][]byte{{21, 1}, {2, 1, 0, 0, 0, 0, 0, 0, 0}, {21, 2, 0, 0, 0, 0, 0, 0, 0}} {
		fields := map[string]any{}
		addStatus(Packet{Action: 2, AppData: app}, fields)
		if len(fields) != 0 {
			t.Fatal(fields)
		}
	}
	for _, n := range []int{0, 255, 256, 1024, 1025} {
		_, err := DecodeOne(fixture(make([]byte, n), 1))
		if (err == nil) != (n <= 1024) {
			t.Fatalf("length %d error %v", n, err)
		}
	}
}
