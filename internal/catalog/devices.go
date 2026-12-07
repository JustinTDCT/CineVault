package catalog

import "time"

// Device is one signed-in device, and where it was last seen.
type Device struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	UserName  string    `json:"user_name,omitempty"`
	Created   time.Time `json:"created_at"`
	LastSeen  time.Time `json:"last_seen_at"`
	LastIP    string    `json:"last_ip,omitempty"`
	LastHome  bool      `json:"last_home"`
	UserAgent string    `json:"user_agent,omitempty"`
	// This is the device asking.
	This bool `json:"this,omitempty"`
}
