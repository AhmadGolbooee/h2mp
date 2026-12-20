package domain

import (
	"strings"
	"time"
)

// LocalAgent is the Mode A co-located Server/ServerAgent identity record.
type LocalAgent struct {
	TenantID         ID         `json:"tenant_id"`
	ServerID         ID         `json:"server_id"`
	AgentID          ID         `json:"agent_id"`
	ServerName       string     `json:"server_name"`
	Status           string     `json:"status"`
	ProtocolVersion  string     `json:"protocol_version"`
	AgentVersion     string     `json:"agent_version"`
	Capabilities     []string   `json:"capabilities"`
	OS               string     `json:"os,omitempty"`
	Arch             string     `json:"arch,omitempty"`
	ClockOffsetMS    *int64     `json:"clock_offset_ms,omitempty"`
	BufferDepthBytes int64      `json:"buffer_depth_bytes"`
	LastHeartbeatAt  *time.Time `json:"last_heartbeat_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// Validate checks the identity fields.
func (a LocalAgent) Validate() error {
	if err := a.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := a.ServerID.Validate("server_id"); err != nil {
		return err
	}
	if err := a.AgentID.Validate("agent_id"); err != nil {
		return err
	}
	if strings.TrimSpace(a.ServerName) == "" || len(a.ServerName) > 128 {
		return ValidationError("server_name", "must be non-empty up to 128 characters")
	}
	if strings.TrimSpace(a.ProtocolVersion) == "" {
		return ValidationError("protocol_version", "must not be empty")
	}
	if strings.TrimSpace(a.AgentVersion) == "" {
		return ValidationError("agent_version", "must not be empty")
	}
	if a.BufferDepthBytes < 0 {
		return ValidationError("buffer_depth_bytes", "must be non-negative")
	}
	return nil
}
