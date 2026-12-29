package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

type mqttCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
	ClientID string `json:"-"`
}

// decodeObject accepts the two platform representations, rejecting null and arrays.
func decodeObject(raw json.RawMessage, target any) error {
	if len(raw) == 0 {
		return fmt.Errorf("missing object")
	}
	if raw[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return err
		}
		raw = json.RawMessage(text)
	}
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 || raw[0] != '{' {
		return fmt.Errorf("expected object")
	}
	return json.Unmarshal(raw, target)
}

func validSource(id string) bool {
	if len(id) != 12 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

// A source is globally ambiguous if multiple access points claim it. Fail closed,
// since the incoming protocol carries no tenant identity.
func boundCredentials(raw json.RawMessage, id string) (mqttCredentials, error) {
	var accesses []struct {
		TenantID string `json:"tenant_id"`
		Devices  []struct {
			ID             string          `json:"id"`
			DeviceNumber   string          `json:"device_number"`
			ProtocolConfig json.RawMessage `json:"protocol_config"`
			Voucher        json.RawMessage `json:"voucher"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(raw, &accesses); err != nil {
		return mqttCredentials{}, err
	}
	var found json.RawMessage
	var tenantID, deviceID string
	matches := 0
	for _, access := range accesses {
		for _, device := range access.Devices {
			var config struct {
				DeviceNumber string `json:"device_number"`
				RemoteID     string `json:"remote_id"`
			}
			if len(device.ProtocolConfig) > 0 && string(device.ProtocolConfig) != "null" {
				if decodeObject(device.ProtocolConfig, &config) != nil {
					continue
				}
			}
			source := config.DeviceNumber
			if source == "" {
				source = config.RemoteID
			}
			// Conflicting explicit upstream identifiers cannot safely select credentials.
			if config.DeviceNumber != "" && config.RemoteID != "" && !strings.EqualFold(config.DeviceNumber, config.RemoteID) {
				continue
			}
			if source == "" {
				source = device.DeviceNumber
			} // legacy raw-source device number only
			if !validSource(source) || !strings.EqualFold(source, id) {
				continue
			}
			matches++
			found = device.Voucher
			tenantID, deviceID = access.TenantID, device.ID
		}
	}
	if matches != 1 {
		return mqttCredentials{}, fmt.Errorf("expected one source binding, got %d", matches)
	}
	var credentials mqttCredentials
	if decodeObject(found, &credentials) != nil || credentials.Username == "" {
		return mqttCredentials{}, fmt.Errorf("bound device has no MQTT credentials")
	}
	clientID, err := bindingClientID(tenantID, deviceID)
	if err != nil {
		return mqttCredentials{}, err
	}
	credentials.ClientID = clientID
	return credentials, nil
}

// ClientIDs contain no voucher material. Domain-separated hashes retain stable
// ownership for a platform binding while changing on tenant/device replacement.
func bindingClientID(tenantID, deviceID string) (string, error) {
	if strings.TrimSpace(deviceID) != "" {
		identity, _ := json.Marshal([]string{tenantID, deviceID})
		digest := sha256.Sum256(identity)
		return "gb26875-d-" + hex.EncodeToString(digest[:]), nil
	}
	return "", fmt.Errorf("platform device id is required for MQTT client identity")
}
