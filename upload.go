package jira

import "io"

// FileUpload is one file part of a multipart upload, e.g. for
// [IssueAttachments.AddAttachment]:
//
//	f, _ := os.Open("report.pdf")
//	defer f.Close()
//	atts, err := c.IssueAttachments.AddAttachment(ctx, "PROJ-1",
//		jira.FileUpload{Name: "report.pdf", Content: f})
//
// Jira detects the content type from the bytes server-side, so only the
// filename and content are needed.
type FileUpload struct {
	// Name is the filename recorded for the multipart part.
	Name string
	// Content is the file's bytes.
	Content io.Reader
}
