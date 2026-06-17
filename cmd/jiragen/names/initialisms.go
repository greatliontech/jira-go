package names

// defaultInitialisms returns the seed acronym set the generator
// capitalises wholesale when converting spec names to Go identifiers
// ("issue_id" → "IssueID", not "IssueId"; "jql" → "JQL"). Kept here as a
// declarative list, easy to scan and extend.
func defaultInitialisms() map[string]bool {
	return map[string]bool{
		"ID":    true,
		"URL":   true,
		"URI":   true,
		"API":   true,
		"HTTP":  true,
		"HTTPS": true,
		"UUID":  true,
		"JSON":  true,
		"XML":   true,
		"HTML":  true,
		"CSV":   true,
		"PDF":   true,
		"JQL":   true, // Jira Query Language
		"ADF":   true, // Atlassian Document Format
		"ARI":   true, // Atlassian Resource Identifier
		"AQL":   true,
		"SLA":   true,
		"JWT":   true,
		"IP":    true,
	}
}
