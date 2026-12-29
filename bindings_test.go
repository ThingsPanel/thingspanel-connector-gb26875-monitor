package main

import (
	"context"
	"encoding/json"
	sdk "github.com/thingspanel/device-connector-sdk-go"
	"testing"
	"time"
)

func TestPlatformBindingFormats(t *testing.T) {
	id := "010203040506"
	for _, tc := range []struct {
		name, device string
		ok           bool
	}{
		{"platform objects", `{"device_number":"svc-campus","protocol_config":{"remote_id":"010203040506"},"voucher":{"username":"bound-user","password":"test"}}`, true},
		{"platform strings", `{"device_number":"svc-campus","protocol_config":"{\"device_number\":\"010203040506\"}","voucher":"{\"username\":\"bound-user\",\"password\":\"test\"}"}`, true},
		{"legacy", `{"device_number":"010203040506","voucher":{"username":"bound-user","password":"test"}}`, true},
		{"missing upstream", `{"device_number":"svc-campus","voucher":{"username":"wrong-user"}}`, false},
		{"explicit different source", `{"device_number":"010203040506","protocol_config":{"remote_id":"111111111111"},"voucher":{"username":"wrong-user"}}`, false},
		{"malformed config", `{"device_number":"010203040506","protocol_config":"broken","voucher":{"username":"wrong-user"}}`, false},
		{"conflicting config", `{"device_number":"svc-campus","protocol_config":{"device_number":"111111111111","remote_id":"010203040506"},"voucher":{"username":"wrong-user"}}`, false},
		{"invalid voucher", `{"device_number":"010203040506","voucher":null}`, false},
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
