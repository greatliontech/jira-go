package names

import "testing"

func TestTypeName(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"issue", "Issue"},
		{"issue_id", "IssueID"},
		{"issueIdOrKey", "IssueIDOrKey"},
		{"jql", "JQL"},
		{"PageBeanComment", "PageBeanComment"},
		{"MandatoryFieldValueForADF", "MandatoryFieldValueForADF"},
		{"Issue comments", "IssueComments"},
		{"issue-link-type", "IssueLinkType"},
		{"JsonContextVariable", "JSONContextVariable"},
		{"customFieldId", "CustomFieldID"},
		{"self", "Self"},
		{"htmlBody", "HTMLBody"},
	}
	for _, c := range cases {
		if got := TypeName(c.in); got != c.want {
			t.Errorf("TypeName(%q) = %q; want %q", c.in, got, c.want)
		}
	}
}

func TestParamName(t *testing.T) {
	cases := []struct{ in, want string }{
		{"issueIdOrKey", "issueIDOrKey"},
		{"id", "id"},
		{"startAt", "startAt"},
		{"project_key", "projectKey"},
		{"jql", "jql"},
	}
	for _, c := range cases {
		if got := ParamName(c.in); got != c.want {
			t.Errorf("ParamName(%q) = %q; want %q", c.in, got, c.want)
		}
	}
}

func TestCanonicalParamKey(t *testing.T) {
	cases := []struct{ in, want string }{
		{"issue_id_or_key", "issueidorkey"},
		{"issueIdOrKey", "issueidorkey"},
		{"issue-id-or-key", "issueidorkey"},
		{"ID", "id"},
		{"", ""},
	}
	for _, c := range cases {
		if got := CanonicalParamKey(c.in); got != c.want {
			t.Errorf("CanonicalParamKey(%q) = %q; want %q", c.in, got, c.want)
		}
	}
}

func TestLowerASCII(t *testing.T) {
	cases := []struct{ in, want string }{
		{"IssueComments", "issuecomments"},
		{"JQL", "jql"},
		{"Myself", "myself"},
	}
	for _, c := range cases {
		if got := LowerASCII(c.in); got != c.want {
			t.Errorf("LowerASCII(%q) = %q; want %q", c.in, got, c.want)
		}
	}
}

func TestRegister(t *testing.T) {
	Register("xyz")
	if got := TypeName("xyz_value"); got != "XYZValue" {
		t.Errorf("Register didn't take effect: %q", got)
	}
}
