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

	"github.com/greatliontech/jira-go/cmd/jiragen/loader"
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

	var paths, ops, schemas int
	if doc.Paths != nil {
		paths = doc.Paths.Len()
		for _, item := range doc.Paths.Map() {
			ops += len(item.Operations())
		}
	}
	if doc.Components != nil {
		schemas = len(doc.Components.Schemas)
	}
	version := ""
	if doc.Info != nil {
		version = doc.Info.Version
	}
	fmt.Printf("loaded %s\n  openapi=%s version=%s\n  paths=%d operations=%d schemas=%d tags=%d\n",
		f.spec, doc.OpenAPI, version, paths, ops, schemas, len(doc.Tags))
	return nil
}
