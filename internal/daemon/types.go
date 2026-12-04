// Package daemon is a small client for tailmixd's local control API.
//
// It declares only the fields the tray reads, so that tailmixd can add fields
// without breaking it, and it does not import tailmix itself, whose module
// pulls in all of Tailscale.
package daemon

import (
	"net/netip"
)

// Status is tailmixd's daemon-wide snapshot (GET /v1/status).
type Status struct {
	// State is "up" or "down".
	State     string    `json:"state"`
	Warnings  []string  `json:"warnings,omitempty"`
	Profiles  []Profile `json:"profiles"`
	ExitNodes ExitNodes `json:"exitNodes"`
}

// Profile is one tailnet or WireGuard profile.
type Profile struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind,omitempty"`
	Enabled bool   `json:"enabled"`
	// RuntimeState is one of disabled, starting, needs-login, running,
	// stopping or error.
	RuntimeState string       `json:"runtimeState"`
	BackendState string       `json:"backendState,omitempty"`
	SelfDNSName  string       `json:"selfDnsName,omitempty"`
	SelfIPs      []netip.Addr `json:"selfIps,omitempty"`
	AuthURL      string       `json:"authUrl,omitempty"`
	LastError    string       `json:"lastError,omitempty"`
}

// ExitNodes is the exit node resource (GET /v1/exit-node). tailmixd keeps one
// exit node for the whole machine, selected in one profile.
type ExitNodes struct {
	Selected       *SelectedExitNode   `json:"selected,omitempty"`
	Available      []AvailableExitNode `json:"available,omitempty"`
	ReconcileError string              `json:"reconcileError,omitempty"`
}

type AvailableExitNode struct {
	ProfileID   string    `json:"profileId"`
	ProfileName string    `json:"profileName"`
	NodeID      string    `json:"nodeId"`
	DNSName     string    `json:"dnsName,omitempty"`
	Online      bool      `json:"online"`
	Location    *Location `json:"location,omitempty"`
}

type SelectedExitNode struct {
	ProfileID   string    `json:"profileId"`
	ProfileName string    `json:"profileName"`
	NodeID      string    `json:"nodeId"`
	DNSName     string    `json:"dnsName,omitempty"`
	Online      bool      `json:"online"`
	Location    *Location `json:"location,omitempty"`
	// State is "installed" once traffic uses the exit node.
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

// Location is set for location-based exit nodes, such as Mullvad's.
type Location struct {
	Country     string `json:"country,omitempty"`
	CountryCode string `json:"countryCode,omitempty"`
	City        string `json:"city,omitempty"`
	CityCode    string `json:"cityCode,omitempty"`
	Priority    int    `json:"priority,omitempty"`
}

// Error is an error response from tailmixd.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

// PermissionDenied reports whether err is tailmixd refusing a change because
// the caller is neither root nor a tailmix operator.
func PermissionDenied(err error) bool {
	var apiErr *Error
	return asError(err, &apiErr) && apiErr.Code == "permission_denied"
}
