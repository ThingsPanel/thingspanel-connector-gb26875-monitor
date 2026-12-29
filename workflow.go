package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"time"
)

// confirmation is a protocol receipt, never a device operation command.
func confirmation(p Packet, now time.Time) []byte {
	b := make([]byte, 30)
	b[0], b[1] = 64, 64
	b[2], b[3] = byte(p.Serial), byte(p.Serial>>8)
	copy(b[4:6], p.Version[:])
	copy(b[6:12], []byte{byte(now.Second()), byte(now.Minute()), byte(now.Hour()), byte(now.Day()), byte(now.Month()), byte(now.Year() - 2000)})
	copy(b[12:18], p.Target[:])
	copy(b[18:24], p.Source[:])
	b[26] = 3
	b[27] = checksum(b[2:27])
	b[28], b[29] = 35, 35
	return b
}

func writeConfirmation(conn net.Conn, p Packet) error {
	b := confirmation(p, time.Now())
	_ = conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	for len(b) > 0 {
		n, err := conn.Write(b)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}

type transmitterSnapshot struct {
	bits  byte
	stamp time.Time
}

// Source timestamps are binary calendar components per figure 17. They lack a
// timezone, so UTC is used solely for ordering, never for displayed wall time.
func transmitterTime(p Packet) (time.Time, bool) {
	b := p.AppData
	if len(b) != 9 || b[0] != 21 || b[1] != 1 {
		return time.Time{}, false
	}
	s := b[3:]
	t := time.Date(2000+int(s[5]), time.Month(s[4]), int(s[3]), int(s[2]), int(s[1]), int(s[0]), 0, time.UTC)
	valid := s[5] <= 99 && t.Year() == 2000+int(s[5]) && int(t.Month()) == int(s[4]) && t.Day() == int(s[3]) && t.Hour() == int(s[2]) && t.Minute() == int(s[1]) && t.Second() == int(s[0])
	return t, valid
}

func (c *connector) addRecovery(p Packet, v map[string]any) (transmitterSnapshot, bool) {
	stamp, ok := transmitterTime(p)
	if !ok || (p.Action != 2 && p.Action != 5) {
		return transmitterSnapshot{}, false
	}
	next := transmitterSnapshot{p.AppData[2], stamp}
	old, exists := c.transmitterStates[sourceID(p.Source)]
	ordered := !exists || stamp.After(old.stamp)
	v["transmitter_recovery_known"] = exists && ordered
	v["transmitter_fire_recovered"] = exists && ordered && old.bits&2 != 0 && next.bits&2 == 0
	v["transmitter_fault_recovered"] = exists && ordered && old.bits&4 != 0 && next.bits&4 == 0
	v["status_order_accepted"] = ordered
	return next, ordered
}

// onPacket serializes state transitions and dedup with the publish result.
func (c *connector) onPacket(ctx context.Context, conn net.Conn, p Packet) error {
	if p.Action == 3 || p.Action == 6 {
		return nil
	} // never acknowledge an acknowledgement
	if p.Action != 2 && p.Action != 5 {
		return fmt.Errorf("unsupported upstream command %d", p.Action)
	}
	err := c.accept(ctx, p)
	if err != nil {
		return err
	}
	if c.confirmUploads && p.Action == 2 {
		return writeConfirmation(conn, p)
	}
	return nil
}
