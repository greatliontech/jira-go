package webhook

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

const samplePayload = `{
  "timestamp": 1700000000000,
  "webhookEvent": "jira:issue_updated",
  "issue_event_type_name": "issue_generic",
  "user": {"accountId": "99:abc", "accountType": "atlassian"},
  "issue": {"id": "10001", "key": "TEST-1"},
  "comment": {"id": "20001", "body": "hi"},
  "changelog": {"id": "12345", "items": [
    {"field": "status", "fieldId": "status", "fieldtype": "jira", "from": "1", "fromString": "Open", "to": "3", "toString": "In Progress"}
  ]}
}`

func TestParse(t *testing.T) {
	ev, err := Parse([]byte(samplePayload))
	if err != nil {
		t.Fatal(err)
	}
	if ev.WebhookEvent != EventIssueUpdated {
		t.Errorf("WebhookEvent = %q", ev.WebhookEvent)
	}
	if ev.IssueEventTypeName != "issue_generic" {
		t.Errorf("IssueEventTypeName = %q", ev.IssueEventTypeName)
	}
	issue, err := ev.Issue()
	if err != nil || issue == nil || issue.Key != "TEST-1" {
		t.Errorf("Issue() = %+v, %v", issue, err)
	}
	user, err := ev.User()
	if err != nil || user == nil || user.AccountID != "99:abc" {
		t.Errorf("User() = %+v, %v", user, err)
	}
	cmt, err := ev.Comment()
	if err != nil || cmt == nil || cmt.ID != "20001" {
		t.Errorf("Comment() = %+v, %v", cmt, err)
	}
	cl, err := ev.Changelog()
	if err != nil || cl == nil || len(cl.Items) != 1 {
		t.Fatalf("Changelog() = %+v, %v", cl, err)
	}
	if cl.Items[0].Field != "status" || cl.Items[0].ToString != "In Progress" {
		t.Errorf("changelog item = %+v", cl.Items[0])
	}
}

func TestParseAbsentSubObjects(t *testing.T) {
	ev, err := Parse([]byte(`{"webhookEvent":"comment_deleted"}`))
	if err != nil {
		t.Fatal(err)
	}
	if iss, _ := ev.Issue(); iss != nil {
		t.Error("Issue() should be nil when absent")
	}
	if cl, _ := ev.Changelog(); cl != nil {
		t.Error("Changelog() should be nil when absent")
	}
}

func sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestVerify(t *testing.T) {
	body := []byte(samplePayload)
	const secret = "topsecret"

	h := http.Header{}
	h.Set("X-Hub-Signature", sign(secret, body))
	if err := Verify(h, body, secret); err != nil {
		t.Errorf("valid signature rejected: %v", err)
	}

	// Wrong secret.
	if err := Verify(h, body, "wrong"); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("wrong secret: got %v, want ErrInvalidSignature", err)
	}
	// Tampered body.
	if err := Verify(h, append(body, '!'), secret); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("tampered body: got %v, want ErrInvalidSignature", err)
	}
	// Missing header.
	if err := Verify(http.Header{}, body, secret); !errors.Is(err, ErrNoSignature) {
		t.Errorf("missing header: got %v, want ErrNoSignature", err)
	}
	// Unsupported method.
	bad := http.Header{}
	bad.Set("X-Hub-Signature", "md5=deadbeef")
	if err := Verify(bad, body, secret); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("unsupported method: got %v, want ErrInvalidSignature", err)
	}
	// Malformed header (no "=").
	noEq := http.Header{}
	noEq.Set("X-Hub-Signature", "sha256")
	if err := Verify(noEq, body, secret); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("malformed header: got %v, want ErrInvalidSignature", err)
	}
	// Non-hex signature.
	nonHex := http.Header{}
	nonHex.Set("X-Hub-Signature", "sha256=zzzz")
	if err := Verify(nonHex, body, secret); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("non-hex signature: got %v, want ErrInvalidSignature", err)
	}
}

func TestReadBodyTooLarge(t *testing.T) {
	big := bytes.Repeat([]byte("a"), 1024)
	req := httptest.NewRequest(http.MethodPost, "/hook", bytes.NewReader(big))
	if _, err := ReadLimit(req, "secret", 512); !errors.Is(err, ErrBodyTooLarge) {
		t.Errorf("oversized body: got %v, want ErrBodyTooLarge", err)
	}
}

func TestReadRequiresSecret(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/hook", bytes.NewReader([]byte(samplePayload)))
	if _, err := Read(req, ""); !errors.Is(err, ErrNoSecret) {
		t.Errorf("Read with empty secret: got %v, want ErrNoSecret", err)
	}
}

func TestReadUnverified(t *testing.T) {
	// No secret + no signature → parses deliberately, without verifying.
	req := httptest.NewRequest(http.MethodPost, "/hook", bytes.NewReader([]byte(samplePayload)))
	ev, err := ReadUnverified(req)
	if err != nil {
		t.Fatalf("ReadUnverified: %v", err)
	}
	if ev.WebhookEvent != EventIssueUpdated {
		t.Errorf("WebhookEvent = %q", ev.WebhookEvent)
	}
}

func TestReadVerifiesAndParses(t *testing.T) {
	body := []byte(samplePayload)
	const secret = "s3cr3t"

	req := httptest.NewRequest(http.MethodPost, "/hook", bytes.NewReader(body))
	req.Header.Set("X-Hub-Signature", sign(secret, body))
	ev, err := Read(req, secret)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if ev.WebhookEvent != EventIssueUpdated {
		t.Errorf("WebhookEvent = %q", ev.WebhookEvent)
	}

	// A configured secret with a bad signature must fail closed.
	req2 := httptest.NewRequest(http.MethodPost, "/hook", bytes.NewReader(body))
	req2.Header.Set("X-Hub-Signature", sign("attacker", body))
	if _, err := Read(req2, secret); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("Read with bad signature: got %v, want ErrInvalidSignature", err)
	}
}
