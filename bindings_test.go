package main

import (
	"context"
	"encoding/json"
	sdk "github.com/thingspanel/device-connector-sdk-go"
	"strings"
	"testing"
	"time"
)

func TestPlatformBindingFormats(t *testing.T) {
	id := "010203040506"
	for _, tc := range []struct {
		name, device string
		ok           bool
	}{
		{"platform objects", `{"id":"platform-device","device_number":"svc-campus","protocol_config":{"remote_id":"010203040506"},"voucher":{"username":"bound-user","password":"test"}}`, true},
		{"platform strings", `{"id":"platform-device","device_number":"svc-campus","protocol_config":"{\"device_number\":\"010203040506\"}","voucher":"{\"username\":\"bound-user\",\"password\":\"test\"}"}`, true},
		{"legacy", `{"id":"platform-device","device_number":"010203040506","voucher":{"username":"bound-user","password":"test"}}`, true},
		{"missing upstream", `{"id":"platform-device","device_number":"svc-campus","voucher":{"username":"wrong-user"}}`, false},
		{"explicit different source", `{"id":"platform-device","device_number":"010203040506","protocol_config":{"remote_id":"111111111111"},"voucher":{"username":"wrong-user"}}`, false},
		{"malformed config", `{"id":"platform-device","device_number":"010203040506","protocol_config":"broken","voucher":{"username":"wrong-user"}}`, false},
		{"conflicting config", `{"id":"platform-device","device_number":"svc-campus","protocol_config":{"device_number":"111111111111","remote_id":"010203040506"},"voucher":{"username":"wrong-user"}}`, false},
		{"invalid voucher", `{"id":"platform-device","device_number":"010203040506","voucher":null}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := json.RawMessage(`[{"tenant_id":"tenant-a","devices":[` + tc.device + `]}]`)
			got, err := boundCredentials(raw, id)
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected success %v", err == nil)
			}
			if tc.ok && (got.Username != "bound-user" || got.Password != "test") {
				t.Fatal("incorrect credentials")
			}
		})
	}
	ambiguous := json.RawMessage(`[{"tenant_id":"a","devices":[{"device_number":"svc-a","protocol_config":{"remote_id":"010203040506"},"voucher":{"username":"a"}}]},{"tenant_id":"b","devices":[{"device_number":"svc-b","protocol_config":{"remote_id":"010203040506"},"voucher":{"username":"b"}}]}]`)
	if _, err := boundCredentials(ambiguous, id); err == nil {
		t.Fatal("cross-tenant ambiguous source accepted")
	}
}

func TestDiscoveryCarriesRemoteID(t *testing.T) {
	c := connector{seen: map[string]time.Time{"010203040506": time.Now()}}
	result, err := c.ListDevices(context.Background(), sdk.DeviceListRequest{})
	if err != nil || len(result.List) != 1 {
		t.Fatal("discovery failed")
	}
	var config map[string]any
	if json.Unmarshal([]byte(result.List[0].ProtocolConfig), &config) != nil || config["remote_id"] != "010203040506" {
		t.Fatal("missing remote_id")
	}
}

func TestRebindChangesMQTTClientIdentity(t *testing.T) {
	record := func(tenant, device string) json.RawMessage {
		raw, _ := json.Marshal([]any{map[string]any{"tenant_id": tenant, "devices": []any{map[string]any{"id": device, "device_number": "svc-platform", "protocol_config": map[string]any{"remote_id": "010203040506"}, "voucher": map[string]any{"username": "private-user", "password": "private-password"}}}}})
		return raw
	}
	old, err := boundCredentials(record("tenant-a", "old-device"), "010203040506")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = boundCredentials(json.RawMessage(`[]`), "010203040506"); err == nil {
		t.Fatal("deleted device accepted")
	}
	next, err := boundCredentials(record("tenant-a", "new-device"), "010203040506")
	if err != nil {
		t.Fatal(err)
	}
	same, err := boundCredentials(record("tenant-a", "new-device"), "010203040506")
	if err != nil {
		t.Fatal(err)
	}
	other, err := boundCredentials(record("tenant-b", "new-device"), "010203040506")
	if err != nil {
		t.Fatal(err)
	}
	if old.ClientID == next.ClientID || next.ClientID != same.ClientID || other.ClientID == next.ClientID {
		t.Fatal("incorrect MQTT identity ownership")
	}
	// Model the platform's persistent ClientID-to-device owner check.
	owners := map[string]string{old.ClientID: "old-device"}
	if owner, ok := owners[next.ClientID]; ok && owner != "new-device" {
		t.Fatal("new binding collided with previous owner")
	}
	if _, err := boundCredentials(record("tenant-a", ""), "010203040506"); err == nil {
		t.Fatal("missing platform id accepted")
	}
	for _, id := range []string{old.ClientID, next.ClientID} {
		if strings.Contains(id, "private-user") || strings.Contains(id, "private-password") {
			t.Fatal("credential leaked in client identity")
		}
	}
}
