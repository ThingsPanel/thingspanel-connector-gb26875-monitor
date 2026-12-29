package main

import (
	"encoding/binary"
	"encoding/hex"
)

// Public GB/T 26875.3-2011 tables 3 and figures 6,7,13,18,19,26.
// State words and GB18030 descriptions are preserved without guessing labels.
func addStatus(p Packet, v map[string]any) {
	if p.Action != 2 && p.Action != 5 {
		return
	}
	b := p.AppData
	if len(b) < 2 {
		return
	}
	size := 0
	switch b[0] {
	case 1:
		size = 10
	case 2:
		size = 46
	case 21:
		size = 7
	default:
		return
	}
	count := int(b[1])
	if count < 1 || len(b) != 2+count*size {
		return
	}
	objects := make([]map[string]any, 0, count)
	for i := 0; i < count; i++ {
		body := b[2+i*size : 2+(i+1)*size]
		obj := map[string]any{"status_time_raw_hex": hex.EncodeToString(body[size-6:])}
		switch b[0] {
		case 1:
			obj["system_type"] = body[0]
			obj["system_address"] = body[1]
			obj["system_status_raw"] = binary.LittleEndian.Uint16(body[2:4])
		case 2:
			obj["system_type"] = body[0]
			obj["system_address"] = body[1]
			obj["component_type"] = body[2]
			obj["component_address_raw_hex"] = hex.EncodeToString(body[3:7])
			obj["component_status_raw"] = binary.LittleEndian.Uint16(body[7:9])
			obj["component_description_gb18030_hex"] = hex.EncodeToString(body[9:40])
		case 21:
			obj["transmitter_status_raw"] = body[0]
			obj["monitoring_mode"] = body[0]&1 != 0
			obj["transmitter_fire"] = body[0]&2 != 0
			obj["transmitter_fault"] = body[0]&4 != 0
		}
		objects = append(objects, obj)
	}
	v["status_type"] = b[0]
	v["status_object_count"] = count
	v["status_objects"] = objects
	if count == 1 {
		for k, val := range objects[0] {
			v[k] = val
		}
	}
}
