package netbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Device represents a NetBox DCIM device (subset of fields).
type Device struct {
	ID      int       `json:"id"`
	Name    string    `json:"name"`
	Serial  string    `json:"serial"`
	Cluster *BriefRef `json:"cluster"`
}

// LookupDevices queries devices using NetBox filter parameters.
func (c *Client) LookupDevices(ctx context.Context, filters url.Values) ([]Device, error) {
	var devices []Device
	if err := c.listAll(ctx, "/api/dcim/devices/", filters, func(results []byte) error {
		var page []Device
		if err := json.Unmarshal(results, &page); err != nil {
			return err
		}
		devices = append(devices, page...)
		return nil
	}); err != nil {
		return nil, err
	}
	return devices, nil
}

// SetDeviceCluster associates a device with a cluster.
func (c *Client) SetDeviceCluster(ctx context.Context, deviceID, clusterID int) error {
	body := map[string]int{"cluster": clusterID}
	return c.do(ctx, http.MethodPatch, fmt.Sprintf("/api/dcim/devices/%d/", deviceID), nil, body, nil)
}
