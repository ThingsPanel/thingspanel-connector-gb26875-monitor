package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdk "github.com/thingspanel/device-connector-sdk-go"
)

func TestPlatformNotificationRoutes(t *testing.T) {
	for _, path := range []string{sdk.PluginNotificationPath, sdk.LegacyNotificationPath} {
		for _, body := range []string{
			`{"message_type":"1","message":"{\"service_access_id\":\"access-001\"}"}`,
			`{"event_type":"device.created","device_id":"svc-new"}`,
			`{"event_type":"device.updated","device_id":"svc-updated"}`,
			`{"event_type":"device.deleted","device_id":"svc-deleted"}`,
		} {
			t.Run(path+body, func(t *testing.T) {
				c := &connector{seen: map[string]time.Time{"010203040506": time.Now()}, events: map[string]time.Time{"packet": time.Now()}}
				server := sdk.NewServer(sdk.ConnectorInfo{}, c)
				rr := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				server.ServeHTTP(rr, req)
				if rr.Code != http.StatusOK || strings.TrimSpace(rr.Body.String()) != `{"ok":true}` {
					t.Fatalf("notification failed %d %s", rr.Code, rr.Body.String())
				}
				if len(c.events) != 0 {
					t.Fatal("dedup not invalidated")
				}
				if len(c.seen) != 1 {
					t.Fatal("observed upstream discovery lost")
				}
			})
		}
	}
}
