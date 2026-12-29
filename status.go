package main

import "encoding/hex"

// GB/T 26875.3-2011 §8.2.1.8 and §8.3.1.9. Only decode a single
// transmission-device status. Never infer a cleared incident from missing data.
func addStatus(p Packet, v map[string]any) {
	b := p.AppData
	if p.Action != 2 || len(b) != 9 || b[0] != 21 || b[1] != 1 {
		return
	}
	v["transmitter_status_raw"] = b[2]
	v["monitoring_mode"] = b[2]&1 != 0
	v["transmitter_fire"] = b[2]&2 != 0
	v["transmitter_fault"] = b[2]&4 != 0
	v["status_time_raw_hex"] = hex.EncodeToString(b[3:])
}
