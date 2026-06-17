// Package webhook receives and verifies Jira Cloud webhook deliveries — the
// POSTs Jira sends to a callback URL configured in the admin UI (Settings >
// System > WebHooks) or via automation.
//
// The OpenAPI document does not describe the delivery body, so this package
// supplies the thin envelope and decodes the embedded objects into the
// generated jira types on demand:
//
//	func handler(w http.ResponseWriter, r *http.Request) {
//		ev, err := webhook.Read(r, secret) // verifies X-Hub-Signature, then parses
//		if err != nil {
//			http.Error(w, "bad webhook", http.StatusBadRequest)
//			return
//		}
//		switch ev.WebhookEvent {
//		case webhook.EventIssueUpdated:
//			issue, _ := ev.Issue()       // *jira.IssueBean
//			cl, _ := ev.Changelog()      // *jira.Changelog
//			...
//		}
//	}
//
// When you set a Secret on the webhook, Jira Cloud signs the body with
// HMAC and sends it in an X-Hub-Signature header (sha256 by default); [Verify]
// and [Read] check it. For a webhook configured without a secret, use
// [ReadUnverified] explicitly.
package webhook

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"strings"

	jira "github.com/greatliontech/jira-go"
)

// EventType identifies a Jira webhook event (the payload's webhookEvent field).
type EventType string

// Webhook event types delivered by Jira Cloud.
const (
	EventIssueCreated EventType = "jira:issue_created"
	EventIssueUpdated EventType = "jira:issue_updated"
	EventIssueDeleted EventType = "jira:issue_deleted"

	EventCommentCreated EventType = "comment_created"
	EventCommentUpdated EventType = "comment_updated"
	EventCommentDeleted EventType = "comment_deleted"

	EventAttachmentCreated EventType = "attachment_created"
	EventAttachmentDeleted EventType = "attachment_deleted"

	EventWorklogCreated EventType = "worklog_created"
	EventWorklogUpdated EventType = "worklog_updated"
	EventWorklogDeleted EventType = "worklog_deleted"

	EventIssuePropertySet     EventType = "issue_property_set"
	EventIssuePropertyDeleted EventType = "issue_property_deleted"
	EventIssueLinkCreated     EventType = "issuelink_created"
	EventIssueLinkDeleted     EventType = "issuelink_deleted"

	EventProjectCreated EventType = "project_created"
	EventProjectUpdated EventType = "project_updated"
	EventProjectDeleted EventType = "project_deleted"

	EventVersionCreated    EventType = "jira:version_created"
	EventVersionUpdated    EventType = "jira:version_updated"
	EventVersionDeleted    EventType = "jira:version_deleted"
	EventVersionReleased   EventType = "jira:version_released"
	EventVersionUnreleased EventType = "jira:version_unreleased"
	EventVersionMoved      EventType = "jira:version_moved"

	EventSprintCreated EventType = "sprint_created"
	EventSprintUpdated EventType = "sprint_updated"
	EventSprintDeleted EventType = "sprint_deleted"
	EventSprintStarted EventType = "sprint_started"
	EventSprintClosed  EventType = "sprint_closed"

	EventBoardCreated              EventType = "board_created"
	EventBoardUpdated              EventType = "board_updated"
	EventBoardDeleted              EventType = "board_deleted"
	EventBoardConfigurationChanged EventType = "board_configuration_changed"

	EventUserCreated EventType = "user_created"
	EventUserUpdated EventType = "user_updated"
	EventUserDeleted EventType = "user_deleted"
)

// Event is a parsed Jira webhook delivery. The embedded objects are kept as
// raw JSON and decoded on demand by the accessors, so a malformed sub-object
// surfaces as an accessor error rather than failing the whole parse. Always
// check the accessor error before using the result.
type Event struct {
	// Timestamp is the event time in epoch milliseconds.
	Timestamp int64 `json:"timestamp"`
	// WebhookEvent is the event type, e.g. EventIssueUpdated.
	WebhookEvent EventType `json:"webhookEvent"`
	// IssueEventTypeName is the finer issue-event classifier on issue events,
	// e.g. "issue_generic", "issue_commented".
	IssueEventTypeName string `json:"issue_event_type_name,omitempty"`

	// Raw embedded objects (decode via the accessors, or unmarshal yourself).
	RawIssue     json.RawMessage `json:"issue,omitempty"`
	RawUser      json.RawMessage `json:"user,omitempty"`
	RawComment   json.RawMessage `json:"comment,omitempty"`
	RawChangelog json.RawMessage `json:"changelog,omitempty"`
}

// Issue decodes the event's issue, or returns nil when absent.
func (e *Event) Issue() (*jira.IssueBean, error) { return decode[jira.IssueBean](e.RawIssue) }

// User decodes the actor that triggered the event, or nil when absent. Jira
// Cloud sends a reduced user object (accountId, accountType, self).
func (e *Event) User() (*jira.User, error) { return decode[jira.User](e.RawUser) }

// Comment decodes the event's comment, or nil when absent.
func (e *Event) Comment() (*jira.Comment, error) { return decode[jira.Comment](e.RawComment) }

// Changelog decodes the event's changelog (id + changed items), or nil when
// absent (present on issue_updated).
func (e *Event) Changelog() (*jira.Changelog, error) { return decode[jira.Changelog](e.RawChangelog) }

func decode[T any](raw json.RawMessage) (*T, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

// Parse decodes a webhook delivery body into an Event. It does not verify the
// signature; use [Verify] or [Read] for that.
func Parse(body []byte) (*Event, error) {
	var e Event
	if err := json.Unmarshal(body, &e); err != nil {
		return nil, fmt.Errorf("webhook: parse body: %w", err)
	}
	return &e, nil
}

// DefaultMaxBodyBytes caps the webhook body [Read] buffers. Without a cap a
// hostile or buggy sender could stream an unbounded body and exhaust memory
// before the signature is even checked. Jira webhook deliveries are small;
// 5 MiB is generous. Use [ReadLimit] to choose a different cap.
const DefaultMaxBodyBytes int64 = 5 << 20

// Read reads, verifies, and parses a webhook request in one call, buffering at
// most DefaultMaxBodyBytes of the body. secret must be non-empty (it returns
// [ErrNoSecret] otherwise) — to receive a webhook configured without a secret,
// use [ReadUnverified] explicitly. See [ReadLimit] to choose the cap.
func Read(r *http.Request, secret string) (*Event, error) {
	return ReadLimit(r, secret, DefaultMaxBodyBytes)
}

// ReadLimit is [Read] with an explicit body-size cap in bytes. A body larger
// than maxBytes is rejected with [ErrBodyTooLarge] before any verification or
// allocation beyond the cap. secret must be non-empty. ReadLimit consumes r.Body.
func ReadLimit(r *http.Request, secret string, maxBytes int64) (*Event, error) {
	if secret == "" {
		return nil, ErrNoSecret
	}
	body, err := readCapped(r, maxBytes)
	if err != nil {
		return nil, err
	}
	if err := Verify(r.Header, body, secret); err != nil {
		return nil, err
	}
	return Parse(body)
}

// ReadUnverified reads (capped at DefaultMaxBodyBytes) and parses a webhook
// request WITHOUT verifying any signature. Use it only when the webhook is
// configured without a secret, or when you verify out of band — otherwise a
// forged request is indistinguishable from a real one.
func ReadUnverified(r *http.Request) (*Event, error) {
	body, err := readCapped(r, DefaultMaxBodyBytes)
	if err != nil {
		return nil, err
	}
	return Parse(body)
}

func readCapped(r *http.Request, maxBytes int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("webhook: read body: %w", err)
	}
	if int64(len(body)) > maxBytes {
		return nil, ErrBodyTooLarge
	}
	return body, nil
}

// Signature-verification errors. Use errors.Is to distinguish them.
var (
	// ErrNoSecret is returned by Read/ReadLimit when no secret is supplied;
	// use ReadUnverified to parse without verification deliberately.
	ErrNoSecret = errors.New("webhook: a secret is required (use ReadUnverified to skip verification)")
	// ErrNoSignature is returned when the X-Hub-Signature header is absent.
	ErrNoSignature = errors.New("webhook: missing X-Hub-Signature header")
	// ErrInvalidSignature is returned when the signature does not match.
	ErrInvalidSignature = errors.New("webhook: signature verification failed")
	// ErrBodyTooLarge is returned when the request body exceeds the cap.
	ErrBodyTooLarge = errors.New("webhook: body exceeds the size limit")
)

// Verify checks the X-Hub-Signature HMAC over body using secret. Jira formats
// the header as "<method>=<hex>" (WebSub), e.g. "sha256=ab12…". It returns nil
// on a valid signature, [ErrNoSignature] when the header is absent, or
// [ErrInvalidSignature] on mismatch. The comparison is constant-time.
func Verify(h http.Header, body []byte, secret string) error {
	sig := h.Get("X-Hub-Signature")
	if sig == "" {
		return ErrNoSignature
	}
	method, hexSig, ok := strings.Cut(sig, "=")
	if !ok {
		return fmt.Errorf("%w: malformed header %q", ErrInvalidSignature, sig)
	}
	newHash, ok := hashByMethod(method)
	if !ok {
		return fmt.Errorf("%w: unsupported method %q", ErrInvalidSignature, method)
	}
	want, err := hex.DecodeString(hexSig)
	if err != nil {
		return fmt.Errorf("%w: non-hex signature", ErrInvalidSignature)
	}
	mac := hmac.New(newHash, []byte(secret))
	mac.Write(body)
	if !hmac.Equal(mac.Sum(nil), want) {
		return ErrInvalidSignature
	}
	return nil
}

// hashByMethod maps a WebSub signature method to its hash constructor. Jira
// uses sha256 by default; sha1/sha512 are accepted in case a tenant configures
// them (the HMAC still requires the secret, so this is not a downgrade).
func hashByMethod(method string) (func() hash.Hash, bool) {
	switch method {
	case "sha256":
		return sha256.New, true
	case "sha1":
		return sha1.New, true
	case "sha512":
		return sha512.New, true
	}
	return nil, false
}
