package emit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
	"github.com/greatliontech/jira-go/cmd/jiragen/names"
)

// Spec writes every Go file the generator produces for one IR Spec into
// outDir:
//
//   - gen_types.go: every Decl plus the union codecs.
//   - gen_<resource>.go: one per Resource (lowercased), with the resource
//     struct, its Params types' methods, the methods, and pagination iterators.
//   - gen_client.go: the Client struct and New constructor.
//
// Each file's import block is derived from the rendered body (see writer.go),
// so imports never drift from what the code references.
func Spec(spec *ir.Spec, outDir string) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	bodies := map[string]string{
		"gen_types.go":  writeTypesFile(spec),
		"gen_client.go": writeClientFile(spec),
	}
	for _, r := range spec.Resources {
		bodies["gen_"+names.LowerASCII(r.Name)+".go"] = writeResourceFile(spec, r)
	}
	fnames := make([]string, 0, len(bodies))
	for f := range bodies {
		fnames = append(fnames, f)
	}
	sort.Strings(fnames)
	var errs []error
	for _, fname := range fnames {
		w := newFileWriter(spec.Package, nil)
		w.write(bodies[fname])
		if err := w.flush(filepath.Join(outDir, fname)); err != nil {
			// Continue so every file is emitted (failed ones land as .bad),
			// surfacing all generator defects in one pass.
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("emit produced %d malformed file(s): %w", len(errs), errors.Join(errs...))
	}
	return nil
}
