package webhook_test

import (
	"fmt"
	"net/http"

	"github.com/greatliontech/jira-go/pkg/webhook"
)

func ExampleRead() {
	// secret is the value you set in the webhook's "Secret" field in Jira.
	secret := "your-webhook-secret"

	http.HandleFunc("/jira/hook", func(w http.ResponseWriter, r *http.Request) {
		ev, err := webhook.Read(r, secret) // verifies X-Hub-Signature, then parses
		if err != nil {
			http.Error(w, "invalid webhook", http.StatusBadRequest)
			return
		}
		switch ev.WebhookEvent {
		case webhook.EventIssueUpdated:
			issue, _ := ev.Issue()  // *jira.IssueBean
			cl, _ := ev.Changelog() // *jira.Changelog (the changed fields)
			fmt.Println("updated", issue.Key, "fields:", len(cl.Items))
		case webhook.EventCommentCreated:
			c, _ := ev.Comment() // *jira.Comment
			fmt.Println("comment on", c.ID)
		}
		w.WriteHeader(http.StatusOK)
	})
}
