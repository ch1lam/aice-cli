// Package session persists AICE source messages as an
// append-only JSONL tree.
package session

// Documented in docs/execution-sessions.md#sessions: keep that section true when this
// file's behavior changes.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/ch1lam/aice-cli/internal/jsonutil"
	"github.com/ch1lam/aice-cli/internal/llm"
)

// RecordType identifies one physical JSONL record.
type RecordType string

const (
	// RecordTypeSession identifies the versioned first record.
	RecordTypeSession RecordType = "session"
	// RecordTypeMessage identifies one ended source message.
	RecordTypeMessage RecordType = "message"
	// RecordTypeCompaction identifies one derived context checkpoint.
	RecordTypeCompaction RecordType = "compaction"
	// RecordTypeTitle identifies a session-wide display title change.
	RecordTypeTitle RecordType = "title"
	// RecordTypeRunConfig identifies a content-addressed request configuration.
	RecordTypeRunConfig RecordType = "run_config"
	// RecordTypeLeaf identifies an append-only move of the active tree leaf.
	RecordTypeLeaf RecordType = "leaf"
)

// CurrentVersion is the session file format written by this build.
const CurrentVersion = 3

// Metadata contains caller-owned values for a new session header.
type Metadata struct {
	ID               string
	CreatedAt        int64
	WorkingDirectory string
}

// Header is the versioned first record in every session file.
type Header struct {
	Type             RecordType `json:"type"`
	Version          int        `json:"version"`
	ID               string     `json:"id"`
	CreatedAt        int64      `json:"created_at"`
	WorkingDirectory string     `json:"working_directory"`
}

// Node is the relationship shared by records that participate in the
// conversation tree. Leaf records move the active pointer and are not nodes.
type Node struct {
	Type      RecordType
	ID        string
	ParentID  string
	Timestamp int64
}

// MessageEntry stores one ended source message. A branch may temporarily end
// with outstanding tool calls; model context is derived only from paired groups.
type MessageEntry struct {
	Type      RecordType       `json:"-"`
	ID        string           `json:"-"`
	ParentID  string           `json:"-"`
	CreatedAt int64            `json:"-"`
	Message   llm.AgentMessage `json:"-"`
}

// CompactionInput contains caller-owned data for a derived checkpoint. An
// empty FirstKeptMessageID means the checkpoint summarizes the entire active
// branch and retains no source messages in the next model context; source messages
// remain in the append-only Session.
type CompactionInput struct {
	ID                   string
	ParentID             string
	CreatedAt            int64
	Summary              string
	TokensBefore         int64
	FirstKeptMessageID   string
	ActiveMessageCount   int
	RetainedMessageCount int
	Usage                llm.Usage
}

// Compaction is one append-only derived context checkpoint.
type Compaction struct {
	Type                 RecordType `json:"type"`
	ID                   string     `json:"id"`
	ParentID             string     `json:"parent_id"`
	CreatedAt            int64      `json:"created_at"`
	Summary              string     `json:"summary"`
	TokensBefore         int64      `json:"tokens_before"`
	FirstKeptMessageID   string     `json:"first_kept_message_id"`
	ActiveMessageCount   int        `json:"active_message_count"`
	RetainedMessageCount int        `json:"retained_message_count"`
	Usage                llm.Usage  `json:"usage"`
}

// Leaf is an append-only move of the active branch pointer. An empty TargetID
// represents the tree root.
type Leaf struct {
	Type      RecordType `json:"type"`
	ID        string     `json:"id"`
	ParentID  string     `json:"parent_id,omitempty"`
	CreatedAt int64      `json:"created_at"`
	TargetID  string     `json:"target_id,omitempty"`
}

// Snapshot is an independent copy of one loaded session.
type Snapshot struct {
	Header      Header
	Messages    []MessageEntry
	Compactions []Compaction
	LeafMoves   []Leaf
	Titles      []TitleRecord
	RunConfigs  []RunConfig
	Order       []string
	LeafID      string
}

// TotalUsage returns all model usage billed while producing the session,
// including abandoned branches and compaction summaries.
func TotalUsage(snapshot Snapshot) llm.Usage {
	return summarizeUsage(snapshot.Messages, snapshot.Compactions).Total
}

// UsageSummary is the usage recorded across every branch, including
// abandoned branches and compaction summaries.
type UsageSummary struct {
	Total llm.Usage
	// LastCall is the latest assistant usage that reported context tokens.
	LastCall llm.Usage
	// Records counts assistant messages, compactions and delegations; Priced counts those
	// that reported a cost.
	Records, Priced int
	// Reviews counts automatic permission decisions; ReviewUsage is what
	// deciding them cost.
	Reviews     int
	ReviewUsage llm.Usage
	// Delegations counts subagent runs; DelegatedUsage is what they cost and
	// is included in Total, since it was spent on this Session's work.
	Delegations    int
	DelegatedUsage llm.Usage
	// Messages and Compactions count the recorded tree nodes.
	Messages, Compactions int
}

// Usage summarizes recorded usage under the Store lock without copying the
// transcript.
func (s *Store) Usage() (UsageSummary, error) {
	if s == nil {
		return UsageSummary{}, fmt.Errorf("session: store is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return summarizeUsage(s.messages, s.compactions), nil
}

func summarizeUsage(messages []MessageEntry, compactions []Compaction) UsageSummary {
	summary := UsageSummary{Messages: len(messages), Compactions: len(compactions)}
	count := func(usage llm.Usage) {
		summary.Total = llm.AddUsage(summary.Total, usage)
		summary.Records++
		if usage.Cost != nil {
			summary.Priced++
		}
	}
	delegated := func(delegations []llm.ToolDelegation) {
		for _, delegation := range delegations {
			summary.Delegations++
			summary.DelegatedUsage = llm.AddUsage(summary.DelegatedUsage, delegation.Usage)
			count(delegation.Usage)
		}
	}
	for _, entry := range messages {
		switch message := entry.Message.(type) {
		case llm.AssistantMessage:
			count(message.Usage)
			if llm.ContextTokens(message.Usage) > 0 {
				summary.LastCall = cloneUsage(message.Usage)
			}
		case llm.ToolResultMessage:
			if message.Details != nil && message.Details.Review != nil {
				summary.Reviews++
				if usage := message.Details.Review.Usage; usage != nil {
					summary.ReviewUsage = llm.AddUsage(summary.ReviewUsage, *usage)
				}
			}
			if message.Details != nil {
				delegated(message.Details.Delegations)
			}
		case llm.UserMessage:
			if message.Notice != nil {
				delegated(message.Notice.Delegations)
			}
		}
	}
	for _, compaction := range compactions {
		count(compaction.Usage)
	}
	return summary
}

// NewID returns a cryptographically random identifier suitable for sessions
// and tree records.
func NewID() (string, error) {
	var entropy [16]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return "", fmt.Errorf("session: generate id: %w", err)
	}
	return hex.EncodeToString(entropy[:]), nil
}

// NewCompaction validates and defensively copies one derived checkpoint.
func NewCompaction(input CompactionInput) (Compaction, error) {
	compaction := Compaction{
		Type:                 RecordTypeCompaction,
		ID:                   input.ID,
		ParentID:             input.ParentID,
		CreatedAt:            input.CreatedAt,
		Summary:              input.Summary,
		TokensBefore:         input.TokensBefore,
		FirstKeptMessageID:   input.FirstKeptMessageID,
		ActiveMessageCount:   input.ActiveMessageCount,
		RetainedMessageCount: input.RetainedMessageCount,
		Usage:                cloneUsage(input.Usage),
	}
	if err := compaction.Validate(); err != nil {
		return Compaction{}, err
	}
	return compaction, nil
}

// Validate checks the intrinsic fields of a derived checkpoint.
func (c Compaction) Validate() error {
	if c.Type != RecordTypeCompaction {
		return fmt.Errorf("session: compaction has type %q", c.Type)
	}
	if err := validateRecordID("compaction", c.ID, false); err != nil {
		return err
	}
	if err := validateRecordID("compaction parent", c.ParentID, false); err != nil {
		return err
	}
	if c.CreatedAt <= 0 {
		return fmt.Errorf("session: compaction creation time must be positive")
	}
	if strings.TrimSpace(c.Summary) == "" {
		return fmt.Errorf("session: compaction summary is required")
	}
	if c.TokensBefore <= 0 {
		return fmt.Errorf("session: compaction tokens before must be positive")
	}
	if c.ActiveMessageCount <= 0 {
		return fmt.Errorf("session: compaction active message count must be positive")
	}
	if c.FirstKeptMessageID == "" {
		if c.RetainedMessageCount != 0 {
			return fmt.Errorf(
				"session: full compaction retained message count must be zero, got %d",
				c.RetainedMessageCount,
			)
		}
		return nil
	}
	if err := validateRecordID(
		"compaction first kept message",
		c.FirstKeptMessageID,
		false,
	); err != nil {
		return err
	}
	if c.RetainedMessageCount <= 0 ||
		c.RetainedMessageCount >= c.ActiveMessageCount {
		return fmt.Errorf(
			"session: compaction retained message count %d is outside active message count %d",
			c.RetainedMessageCount,
			c.ActiveMessageCount,
		)
	}
	return nil
}

// NewLeaf validates one active-branch move record.
func NewLeaf(
	id string,
	parentID string,
	targetID string,
	createdAt int64,
) (Leaf, error) {
	leaf := Leaf{
		Type:      RecordTypeLeaf,
		ID:        id,
		ParentID:  parentID,
		CreatedAt: createdAt,
		TargetID:  targetID,
	}
	if err := leaf.Validate(); err != nil {
		return Leaf{}, err
	}
	return leaf, nil
}

// Validate checks the intrinsic fields of an active-branch move.
func (l Leaf) Validate() error {
	if l.Type != RecordTypeLeaf {
		return fmt.Errorf("session: leaf has type %q", l.Type)
	}
	if err := validateRecordID("leaf", l.ID, false); err != nil {
		return err
	}
	if err := validateRecordID("leaf parent", l.ParentID, true); err != nil {
		return err
	}
	if err := validateRecordID("leaf target", l.TargetID, true); err != nil {
		return err
	}
	if l.CreatedAt <= 0 {
		return fmt.Errorf("session: leaf creation time must be positive")
	}
	return nil
}

type messageJSON struct {
	Type      RecordType      `json:"type"`
	ID        string          `json:"id"`
	ParentID  string          `json:"parent_id,omitempty"`
	CreatedAt int64           `json:"created_at"`
	Message   json.RawMessage `json:"message"`
}

// NewMessage validates and defensively copies one source message.
func NewMessage(id, parentID string, createdAt int64, message llm.AgentMessage) (MessageEntry, error) {
	// At the write boundary, keep the returned entry identical to its JSONL
	// representation (including UTF-8 replacement and RawMessage whitespace).
	encoded, err := llm.MarshalAgentMessages([]llm.AgentMessage{message})
	if err != nil {
		return MessageEntry{}, err
	}
	cloned, err := llm.UnmarshalAgentMessages(encoded)
	if err != nil {
		return MessageEntry{}, err
	}
	entry := MessageEntry{Type: RecordTypeMessage, ID: id, ParentID: parentID, CreatedAt: createdAt, Message: cloned[0]}
	if err := entry.Validate(); err != nil {
		return MessageEntry{}, err
	}
	return entry, nil
}

// Validate checks intrinsic fields; parent/tool pairing is checked by Store.
func (e MessageEntry) Validate() error {
	if e.Type != RecordTypeMessage {
		return fmt.Errorf("session: message has type %q", e.Type)
	}
	if err := validateRecordID("message", e.ID, false); err != nil {
		return err
	}
	if err := validateRecordID("message parent", e.ParentID, true); err != nil {
		return err
	}
	if e.CreatedAt <= 0 {
		return fmt.Errorf("session: message creation time must be positive")
	}
	// Structural validation only: encoding happens once, when the record is
	// written, and replay validates what it decoded.
	var err error
	switch message := e.Message.(type) {
	case llm.UserMessage:
		err = message.Validate()
	case llm.ToolResultMessage:
		err = message.Validate()
	case llm.AssistantMessage:
		switch message.StopReason {
		case llm.StopReasonStop, llm.StopReasonLength, llm.StopReasonToolUse,
			llm.StopReasonPause, llm.StopReasonRefusal, llm.StopReasonError, llm.StopReasonAborted:
		default:
			return fmt.Errorf("session: source assistant has no valid terminal stop reason %q", message.StopReason)
		}
		err = message.Validate()
	default:
		return fmt.Errorf("session: source message has unsupported or derived type %T", e.Message)
	}
	if err != nil {
		return fmt.Errorf("session: validate message: %w", err)
	}
	return nil
}

// MarshalJSON preserves the concrete source message as a single JSON object.
func (e MessageEntry) MarshalJSON() ([]byte, error) {
	if err := e.Validate(); err != nil {
		return nil, err
	}
	message, err := json.Marshal(e.Message)
	if err != nil {
		return nil, fmt.Errorf("session: encode source message: %w", err)
	}
	return json.Marshal(messageJSON{Type: e.Type, ID: e.ID, ParentID: e.ParentID, CreatedAt: e.CreatedAt, Message: message})
}

// UnmarshalJSON restores the source message, rejecting unknown record fields.
func (e *MessageEntry) UnmarshalJSON(data []byte) error {
	if e == nil {
		return fmt.Errorf("session: decode message into nil receiver")
	}
	var raw messageJSON
	if err := jsonutil.DecodeStrict(data, &raw); err != nil {
		return fmt.Errorf("session: decode message: %w", err)
	}
	if len(raw.Message) == 0 {
		return fmt.Errorf("session: decode message: source message is missing")
	}
	messages, err := llm.UnmarshalAgentMessages(slices.Concat([]byte{'['}, raw.Message, []byte{']'}))
	if err != nil {
		return fmt.Errorf("session: decode source message: %w", err)
	}
	decoded := MessageEntry{Type: raw.Type, ID: raw.ID, ParentID: raw.ParentID, CreatedAt: raw.CreatedAt, Message: messages[0]}
	if err := decoded.Validate(); err != nil {
		return err
	}
	*e = decoded
	return nil
}

func validateRecordID(label string, id string, allowEmpty bool) error {
	if strings.TrimSpace(id) == "" {
		if allowEmpty && id == "" {
			return nil
		}
		return fmt.Errorf("session: %s id is required", label)
	}
	if strings.IndexByte(id, 0) >= 0 {
		return fmt.Errorf("session: %s id contains a null byte", label)
	}
	return nil
}

func cloneEntries(messages []MessageEntry) ([]MessageEntry, error) {
	cloned := make([]MessageEntry, len(messages))
	for i, entry := range messages {
		message, err := llm.CloneAgentMessage(entry.Message)
		if err != nil {
			return nil, fmt.Errorf("session: clone message %d: %w", i, err)
		}
		cloned[i] = entry
		cloned[i].Message = message
	}
	return cloned, nil
}

func cloneCompactions(compactions []Compaction) []Compaction {
	cloned := make([]Compaction, len(compactions))
	for index, compaction := range compactions {
		cloned[index] = compaction
		cloned[index].Usage = cloneUsage(compaction.Usage)
	}
	return cloned
}

func cloneLeaves(leaves []Leaf) []Leaf {
	return append([]Leaf(nil), leaves...)
}

func cloneUsage(usage llm.Usage) llm.Usage {
	cloned := usage
	if usage.Cost != nil {
		cost := *usage.Cost
		cloned.Cost = &cost
	}
	return cloned
}
