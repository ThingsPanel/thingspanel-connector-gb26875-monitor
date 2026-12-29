package main

import (
	"context"
	"time"

	sdk "github.com/thingspanel/device-connector-sdk-go"
)

var _ sdk.NotificationHandler = (*connector)(nil)

// OnEvent acknowledges binding mutations on both SDK notification routes.
// Credentials are fetched from ServiceAccessList on every new packet. Clearing
// dedup allows the transmitter to retry an identical packet after re-binding.
// Discovery stays populated because it describes observed upstream transmitters.
func (c *connector) OnEvent(_ context.Context, _ sdk.EventNotification) error {
	c.workflowMu.Lock()
	defer c.workflowMu.Unlock()
	c.mu.Lock()
	c.events = make(map[string]time.Time)
	c.transmitterStates = nil
	c.mu.Unlock()
	return nil
}
