package domain

import (
	"encoding/json"
	"fmt"
	"time"
)

// Monitor is one heartbeat or pull check with its current state.
type Monitor struct {
	ID        string
	ProjectID string
	OrgID     string
	Slug      string
	Name      string
	Kind      Kind
	Tags      []string
	// Heartbeat is set when Kind is heartbeat; Pull for every other kind.
	Heartbeat *HeartbeatSpec
	Pull      *PullSpec

	State      State
	StateSince time.Time
	// BaseAt is the instant the next expected ping is computed from: the
	// creation time, the last ok, or the resume time.
	BaseAt     time.Time
	LastObsAt  *time.Time
	LastOkAt   *time.Time
	NextDueAt  *time.Time
	Paused     bool
	FailStreak int
	OkStreak   int
	// RunStartedAt and RunID track an open start signal for max_runtime.
	RunStartedAt *time.Time
	RunID        string
	// AgentID is the agent assigned to run a remote check; server state,
	// never part of the spec.
	AgentID   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Validate checks the identity fields and the kind-specific spec.
func (m *Monitor) Validate() error {
	ve := &ValidationError{}
	if !ValidSlug(m.Slug) {
		ve.Add("slug", "must be lowercase letters, digits and dashes, at most 64 characters")
	}
	if m.Name == "" {
		ve.Add("name", "must not be empty")
	} else if len([]rune(m.Name)) > MaxNameLen {
		ve.Addf("name", "at most %d characters", MaxNameLen)
	}
	if !m.Kind.Valid() {
		ve.Addf("kind", "unknown kind %q", string(m.Kind))
	}
	ValidateTags(ve, "tags", m.Tags)
	merge := func(err error) {
		if err == nil {
			return
		}
		if sub, ok := AsValidation(err); ok {
			ve.Errors = append(ve.Errors, sub.Errors...)
		} else {
			ve.Add("spec", err.Error())
		}
	}
	switch {
	case m.Kind == KindHeartbeat:
		if m.Heartbeat == nil {
			ve.Add("schedule", "set period or cron")
		} else {
			merge(m.Heartbeat.Validate())
		}
	case m.Kind.IsPull():
		if m.Pull == nil {
			ve.Addf(string(m.Kind), "set the %s block", string(m.Kind))
		} else {
			merge(m.Pull.Validate(m.Kind))
		}
	}
	return ve.OrNil()
}

// Normalize fills spec defaults for whichever spec the kind uses.
func (m *Monitor) Normalize() {
	if m.Heartbeat != nil {
		m.Heartbeat.Normalize()
	}
	if m.Pull != nil {
		m.Pull.Normalize()
	}
}

// SpecJSON encodes the kind-specific spec for storage.
func (m *Monitor) SpecJSON() ([]byte, error) {
	switch m.Kind {
	case KindHeartbeat:
		if m.Heartbeat == nil {
			return nil, fmt.Errorf("heartbeat monitor %s has no spec", m.Slug)
		}
		return json.Marshal(m.Heartbeat)
	case KindHTTP, KindTCP, KindDNS, KindTLS, KindICMP:
		if m.Pull == nil {
			return nil, fmt.Errorf("%s monitor %s has no spec", m.Kind, m.Slug)
		}
		return json.Marshal(m.Pull)
	default:
		return nil, fmt.Errorf("kind %s not supported", m.Kind)
	}
}

// SetSpecJSON decodes a stored spec according to the kind.
func (m *Monitor) SetSpecJSON(raw []byte) error {
	switch m.Kind {
	case KindHeartbeat:
		s, err := ParseHeartbeatSpec(raw)
		if err != nil {
			return err
		}
		m.Heartbeat = s
		return nil
	case KindHTTP, KindTCP, KindDNS, KindTLS, KindICMP:
		s, err := ParsePullSpec(raw)
		if err != nil {
			return err
		}
		m.Pull = s
		return nil
	default:
		return fmt.Errorf("kind %s not supported", m.Kind)
	}
}

// TagsJSON encodes tags for storage.
func (m *Monitor) TagsJSON() string {
	b, _ := json.Marshal(NormalizeTags(m.Tags))
	if b == nil {
		return "[]"
	}
	return string(b)
}

// ParseTags decodes a stored tag list.
func ParseTags(raw string) []string {
	var tags []string
	if err := json.Unmarshal([]byte(raw), &tags); err != nil {
		return nil
	}
	return tags
}

// HasAllTags reports whether the monitor carries every tag in want. An
// empty want matches everything.
func (m *Monitor) HasAllTags(want []string) bool {
	for _, w := range want {
		found := false
		for _, t := range m.Tags {
			if t == w {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// Observation is one ping, local check result or agent result.
type Observation struct {
	ID         string
	MonitorID  string
	ProjectID  string
	At         time.Time
	Source     string
	Signal     Signal
	OK         bool
	LatencyMs  *int64
	ExitCode   *int64
	DurationMs *int64
	RunID      string
	RemoteAddr string
	UserAgent  string
	HasBody    bool
	Detail     map[string]any
}

// Event is one state flip.
type Event struct {
	ID            string
	MonitorID     string
	ProjectID     string
	At            time.Time
	From          State
	To            State
	Reason        string
	ObservationID string
}

// Incident is opened on down and closed on up.
type Incident struct {
	ID          string
	MonitorID   string
	MonitorSlug string
	MonitorName string
	MonitorTags []string
	// Reason is the opening event's reason.
	Reason       string
	ProjectID    string
	OpenedAt     time.Time
	ResolvedAt   *time.Time
	AckedBy      string
	AckedAt      *time.Time
	OpenEventID  string
	CloseEventID string
	// Note is what people wrote about the incident; status pages show it.
	Note string
}

// Open reports whether the incident is unresolved.
func (i *Incident) Open() bool { return i.ResolvedAt == nil }
