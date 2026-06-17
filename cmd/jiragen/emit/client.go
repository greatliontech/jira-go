package emit

import "github.com/greatliontech/jira-go/cmd/jiragen/ir"

// writeClientFile emits gen_client.go: the Client struct with one field per
// resource and a New constructor that builds the transport from options and
// wires the resources. New references the hand-written Option type and the
// transport package.
func writeClientFile(spec *ir.Spec) string {
	w := newFileWriter(spec.Package, nil)
	w.write("// Client is the generated Jira Cloud REST API client. Resource fields\n")
	w.write("// group endpoints by their tag.\n")
	w.write("type Client struct {\n")
	w.write("\tt *transport.Transport\n\n")
	for _, r := range spec.Resources {
		w.printf("\t// %s groups the %s endpoints.\n", r.Name, r.Name)
		w.printf("\t%s *%s\n", r.Name, r.Name)
	}
	w.write("}\n\n")

	w.write("// New builds a Client. Pass one base-URL option (SiteBaseURL or\n")
	w.write("// CloudBaseURL) and one auth option (BasicAuth or OAuth2), e.g.:\n")
	w.write("//\n")
	w.write("//\tc, err := jira.New(jira.SiteBaseURL(\"your-domain\"), jira.BasicAuth(email, token))\n")
	w.write("func New(opts ...Option) (*Client, error) {\n")
	w.write("\tvar cfg transport.Config\n")
	w.write("\tfor _, o := range opts {\n\t\to(&cfg)\n\t}\n")
	w.write("\tt, err := transport.New(cfg)\n")
	w.write("\tif err != nil {\n\t\treturn nil, err\n\t}\n")
	w.write("\tc := &Client{t: t}\n")
	for _, r := range spec.Resources {
		w.printf("\tc.%s = &%s{t: t}\n", r.Name, r.Name)
	}
	w.write("\treturn c, nil\n}\n")
	return w.buf.String()
}
