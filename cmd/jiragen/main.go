// Command jiragen generates the idiomatic Go Jira client in package jira from the
// vendored Jira Cloud OpenAPI document.
//
// The pipeline is loader -> build -> lower -> emit; see docs/spec.md and docs/plan.md.
// This file is currently the entrypoint skeleton: it loads and summarizes the spec.
// Subsequent chunks wire the build/lower/emit stages.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/greatliontech/jira-go/cmd/jiragen/build"
	"github.com/greatliontech/jira-go/cmd/jiragen/emit"
	"github.com/greatliontech/jira-go/cmd/jiragen/loader"
	"github.com/greatliontech/jira-go/cmd/jiragen/lower"
)

type flags struct {
	spec              string
	pkg               string
	out               string
	resources         resourceList
	includeDeprecated bool
	errPrefix         string
	verbose           bool
}

type resourceList []string

func (r *resourceList) String() string { return fmt.Sprint([]string(*r)) }
func (r *resourceList) Set(v string) error {
	*r = append(*r, v)
	return nil
}

func parseFlags() flags {
	var f flags
	flag.StringVar(&f.spec, "spec", "specs/jira-platform.json", "path to the vendored OpenAPI document")
	flag.StringVar(&f.pkg, "package", "jira", "Go package name for generated files")
	flag.StringVar(&f.out, "out", "jira", "output directory for generated files")
	flag.Var(&f.resources, "resource", "tag to emit (repeatable); omit for all")
	flag.BoolVar(&f.includeDeprecated, "include-deprecated", false, "include deprecated operations")
	flag.StringVar(&f.errPrefix, "err-prefix", "jira", "prefix for validation error messages")
	flag.BoolVar(&f.verbose, "v", false, "verbose output")
	flag.Parse()
	return f
}

func main() {
	if err := run(parseFlags()); err != nil {
		fmt.Fprintln(os.Stderr, "jiragen:", err)
		os.Exit(1)
	}
}

func run(f flags) error {
	doc, err := loader.Load(f.spec)
	if err != nil {
		return fmt.Errorf("load %s: %w", f.spec, err)
	}
	spec, err := build.FromOpenAPI(doc, build.Config{
		Package:           f.pkg,
		ResourceAllow:     f.resources,
		IncludeDeprecated: f.includeDeprecated,
		ErrPrefix:         f.errPrefix,
	})
	if err != nil {
		return fmt.Errorf("build IR: %w", err)
	}
	lower.RunAll(spec)
	if f.verbose {
		methods := 0
		for _, r := range spec.Resources {
			methods += len(r.Methods)
		}
		fmt.Printf("generated %d decls, %d resources, %d methods\n", len(spec.Decls), len(spec.Resources), methods)
	}
	if err := emit.Spec(spec, f.out); err != nil {
		return fmt.Errorf("emit: %w", err)
	}
	return nil
}
