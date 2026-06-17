package lower

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/greatliontech/jira-go/cmd/jiragen/ir"
)

// Validators populates Method.Validators by walking each method's
// request-body and opts (query-params) structs, emitting a pre-flight check
// per required field plus value-range / length / pattern checks. The walker
// recurses into nested structs (with a nil-guard prepended for pointer
// fields) and lifts conditional-required anyOf groups. Cycle-guarded.
func Validators(spec *ir.Spec) {
	declByName := indexDecls(spec.Decls)
	for _, r := range spec.Resources {
		for _, m := range r.Methods {
			if m.BodyParam != nil {
				if rootName := bodyDeclName(m.BodyParam.Type); rootName != "" {
					if root := declByName[rootName]; root != nil && root.Kind == ir.DeclStruct {
						visited := map[string]bool{rootName: true}
						m.Validators = append(m.Validators,
							walkValidators(root, "req", rootName, declByName, visited, spec.ErrPrefix)...)
					}
				}
			}
			if m.OptsParam != nil {
				m.Validators = append(m.Validators,
					optsValidators(m.OptsParam.Type, declByName, spec.ErrPrefix)...)
			}
		}
	}
}

// optsValidators returns required-field checks for a method's opts struct.
// When the struct has any required field, opts itself is required: a single
// `opts == nil` check is emitted first so subsequent field checks can
// dereference opts safely.
func optsValidators(optsType *ir.Type, declByName map[string]*ir.Decl, errPrefix string) []ir.Validator {
	rootName := bodyDeclName(optsType)
	if rootName == "" {
		return nil
	}
	root := declByName[rootName]
	if root == nil || root.Kind != ir.DeclStruct {
		return nil
	}
	hasRequired := false
	for _, f := range root.Fields {
		if f.Required {
			hasRequired = true
			break
		}
	}
	if !hasRequired {
		return nil
	}
	out := []ir.Validator{{
		Cond:    "opts == nil",
		Message: errPrefix + ": " + rootName + " is required",
	}}
	visited := map[string]bool{rootName: true}
	out = append(out, walkValidators(root, "opts", rootName, declByName, visited, errPrefix)...)
	return out
}

func walkValidators(d *ir.Decl, exprPrefix, jsonPathPrefix string, declByName map[string]*ir.Decl, visited map[string]bool, errPrefix string) []ir.Validator {
	var out []ir.Validator
	if len(d.AnyOfRequiredGroups) > 0 {
		out = append(out, anyOfGroupValidator(d, exprPrefix, jsonPathPrefix, errPrefix, declByName)...)
	}
	for _, f := range d.Fields {
		expr := exprPrefix + "." + f.GoName
		jsonPath := jsonPathPrefix + "." + f.JSONName
		if f.Required {
			if cond := unsetCond(f.Type, expr, declByName); cond != "" {
				out = append(out, ir.Validator{
					Cond:    cond,
					Message: errPrefix + ": " + jsonPath + " is required",
				})
			}
		}
		out = append(out, constraintValidators(f, expr, jsonPath, errPrefix, declByName)...)
		if !f.Required {
			continue
		}
		nestedName, isPointer := nestedStructName(f.Type)
		if nestedName == "" || visited[nestedName] {
			continue
		}
		nested := declByName[nestedName]
		if nested == nil || nested.Kind != ir.DeclStruct {
			continue
		}
		visited[nestedName] = true
		inner := walkValidators(nested, expr, jsonPath, declByName, visited, errPrefix)
		delete(visited, nestedName)
		if isPointer {
			for _, v := range inner {
				out = append(out, ir.Validator{
					Cond:    expr + " != nil && " + v.Cond,
					Message: v.Message,
					Uses:    v.Uses,
				})
			}
		} else {
			out = append(out, inner...)
		}
	}
	return out
}

// constraintValidators emits one validator per spec-declared value-range,
// length, or pattern constraint. Optional fields get a "present" guard.
func constraintValidators(f *ir.Field, expr, jsonPath, errPrefix string, declByName map[string]*ir.Decl) []ir.Validator {
	if f == nil || f.Type == nil {
		return nil
	}
	var out []ir.Validator
	present := presentGuard(f, expr)
	if isStringLikeValidatable(f.Type, declByName) {
		base := stringAccess(f.Type, expr)
		if f.MinLength > 0 {
			out = append(out, wrapGuard(ir.Validator{
				Cond:    "len(" + base + ") < " + strconv.FormatUint(f.MinLength, 10),
				Message: fmt.Sprintf("%s: %s must be at least %d characters", errPrefix, jsonPath, f.MinLength),
			}, present))
		}
		if f.MaxLength > 0 {
			out = append(out, wrapGuard(ir.Validator{
				Cond:    "len(" + base + ") > " + strconv.FormatUint(f.MaxLength, 10),
				Message: fmt.Sprintf("%s: %s must be at most %d characters", errPrefix, jsonPath, f.MaxLength),
			}, present))
		}
		if f.Pattern != "" {
			out = append(out, wrapGuard(ir.Validator{
				Cond:    "!validate.MatchPattern(" + strconv.Quote(f.Pattern) + ", " + base + ")",
				Message: fmt.Sprintf("%s: %s must match pattern %s", errPrefix, jsonPath, f.Pattern),
				Uses:    ir.UsesPattern,
			}, present))
		}
	}
	if isNumericValidatable(f.Type) {
		base := numericAccess(f.Type, expr)
		numericUses := ir.ValidatorUses(0)
		if isJSONNumber(f.Type) {
			numericUses |= ir.UsesNumberAsFloat
		}
		if f.Minimum != nil {
			op := "<"
			if f.ExclusiveMin {
				op = "<="
			}
			out = append(out, wrapGuard(ir.Validator{
				Cond:    base + " " + op + " " + formatNumericLiteral(*f.Minimum, f.Type),
				Message: fmt.Sprintf("%s: %s must be %s %s", errPrefix, jsonPath, boundWord("minimum", f.ExclusiveMin), formatNumericLiteral(*f.Minimum, f.Type)),
				Uses:    numericUses,
			}, numericPresentGuard(f, expr)))
		}
		if f.Maximum != nil {
			op := ">"
			if f.ExclusiveMax {
				op = ">="
			}
			out = append(out, wrapGuard(ir.Validator{
				Cond:    base + " " + op + " " + formatNumericLiteral(*f.Maximum, f.Type),
				Message: fmt.Sprintf("%s: %s must be %s %s", errPrefix, jsonPath, boundWord("maximum", f.ExclusiveMax), formatNumericLiteral(*f.Maximum, f.Type)),
				Uses:    numericUses,
			}, numericPresentGuard(f, expr)))
		}
	}
	if f.Type.IsSlice() {
		if f.MinItems > 0 && f.Required {
			out = append(out, ir.Validator{
				Cond:    "uint64(len(" + expr + ")) < " + strconv.FormatUint(f.MinItems, 10),
				Message: fmt.Sprintf("%s: %s must contain at least %d items", errPrefix, jsonPath, f.MinItems),
			})
		}
		if f.MaxItems > 0 {
			out = append(out, ir.Validator{
				Cond:    "uint64(len(" + expr + ")) > " + strconv.FormatUint(f.MaxItems, 10),
				Message: fmt.Sprintf("%s: %s must contain at most %d items", errPrefix, jsonPath, f.MaxItems),
			})
		}
	}
	return out
}

func wrapGuard(v ir.Validator, guard string) ir.Validator {
	if guard == "" {
		return v
	}
	v.Cond = guard + " && " + v.Cond
	return v
}

func isJSONNumber(t *ir.Type) bool {
	for t != nil && t.IsPointer() {
		t = t.Elem
	}
	return t != nil && t.Shape() == ir.ShapeJSONNumber
}

func presentGuard(f *ir.Field, expr string) string {
	if f.Required {
		return ""
	}
	if f.Type.IsPointer() {
		return expr + " != nil"
	}
	if f.Type.IsSlice() {
		return "len(" + expr + ") > 0"
	}
	if f.Type.IsStringLike() {
		return expr + ` != ""`
	}
	if f.Type.IsNumeric() {
		return expr + ` != 0`
	}
	return ""
}

func numericPresentGuard(f *ir.Field, expr string) string {
	if f.Required {
		return ""
	}
	if f.Type.IsPointer() {
		return expr + " != nil"
	}
	if f.Type.Kind == ir.KindPrim && f.Type.Name == "json.Number" {
		return expr + ` != ""`
	}
	return expr + " != 0"
}

func stringAccess(t *ir.Type, expr string) string {
	if t.IsPointer() {
		return "*" + expr
	}
	if t.IsNamed() || (t.Kind == ir.KindPrim && t.Name == "json.Number") {
		return "string(" + expr + ")"
	}
	return expr
}

func numericAccess(t *ir.Type, expr string) string {
	if t.IsPointer() {
		return "*" + expr
	}
	if t.Kind == ir.KindPrim && t.Name == "json.Number" {
		return "validate.NumberAsFloat(" + expr + ")"
	}
	return expr
}

func isStringLikeValidatable(t *ir.Type, declByName map[string]*ir.Decl) bool {
	if t == nil {
		return false
	}
	target := t
	for target.IsPointer() {
		target = target.Elem
	}
	if !target.IsStringLike() {
		return false
	}
	if !target.IsNamed() {
		return true
	}
	if declByName == nil {
		return true
	}
	d := declByName[target.Name]
	if d == nil {
		return true
	}
	switch d.Kind {
	case ir.DeclStruct, ir.DeclInterface:
		return false
	case ir.DeclAlias:
		if d.AliasTarget != nil && d.AliasTarget.Kind == ir.KindMap {
			return false
		}
	}
	return true
}

func isNumericValidatable(t *ir.Type) bool {
	if t == nil {
		return false
	}
	target := t
	for target.IsPointer() {
		target = target.Elem
	}
	return target.IsNumeric()
}

func formatNumericLiteral(v float64, t *ir.Type) string {
	target := t
	for target != nil && target.IsPointer() {
		target = target.Elem
	}
	if target != nil && target.Kind == ir.KindPrim {
		switch target.Name {
		case "int", "int32", "int64":
			return strconv.FormatInt(int64(v), 10)
		}
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func boundWord(base string, exclusive bool) string {
	if exclusive {
		return "strictly " + base[:len(base)-4]
	}
	return "at " + base
}

func anyOfGroupValidator(d *ir.Decl, exprPrefix, jsonPath, errPrefix string, declByName map[string]*ir.Decl) []ir.Validator {
	jsonByName := map[string]*ir.Field{}
	for _, f := range d.Fields {
		jsonByName[f.JSONName] = f
	}
	var groupExprs []string
	var groupLabels []string
	for _, group := range d.AnyOfRequiredGroups {
		var conds []string
		var labels []string
		for _, jsonName := range group {
			f := jsonByName[jsonName]
			if f == nil {
				continue
			}
			cond := unsetCond(f.Type, exprPrefix+"."+f.GoName, declByName)
			if cond == "" {
				continue
			}
			conds = append(conds, "!("+cond+")")
			labels = append(labels, jsonName)
		}
		if len(conds) == 0 {
			continue
		}
		sort.Strings(labels)
		groupExprs = append(groupExprs, "("+strings.Join(conds, " && ")+")")
		groupLabels = append(groupLabels, "("+strings.Join(labels, " AND ")+")")
	}
	if len(groupExprs) == 0 {
		return nil
	}
	return []ir.Validator{{
		Cond:    "!(" + strings.Join(groupExprs, " || ") + ")",
		Message: errPrefix + ": " + jsonPath + " requires one of: " + strings.Join(groupLabels, " OR "),
	}}
}

func nestedStructName(t *ir.Type) (string, bool) {
	if t == nil {
		return "", false
	}
	if t.IsPointer() {
		if t.Elem != nil && t.Elem.IsNamed() {
			return t.Elem.Name, true
		}
		return "", false
	}
	if t.IsNamed() {
		return t.Name, false
	}
	return "", false
}

func bodyDeclName(t *ir.Type) string {
	for t != nil && t.IsPointer() {
		t = t.Elem
	}
	if t == nil || !t.IsNamed() {
		return ""
	}
	return t.Name
}

// unsetCond returns a Go boolean expression that is true when expr of type t
// is unset. Returns "" when no meaningful check applies (e.g. bool, value
// struct — the latter recurses instead).
func unsetCond(t *ir.Type, expr string, declByName map[string]*ir.Decl) string {
	if t == nil {
		return ""
	}
	if t.IsPointer() {
		return expr + " == nil"
	}
	if t.IsSlice() {
		return "len(" + expr + ") == 0"
	}
	if t.Kind == ir.KindMap {
		return "len(" + expr + ") == 0"
	}
	if t.Kind == ir.KindRaw {
		return expr + " == nil"
	}
	if t.Kind == ir.KindPrim {
		switch t.Name {
		case "string", "json.Number":
			return expr + ` == ""`
		case "time.Time", "core.DateTime", "core.Date":
			return expr + ".IsZero()"
		case "int", "int32", "int64":
			return expr + " == 0"
		case "float32", "float64":
			return expr + " == 0"
		case "bool":
			return ""
		case "any":
			return expr + " == nil"
		}
		return ""
	}
	if t.IsNamed() && declByName != nil {
		decl := declByName[t.Name]
		if decl == nil {
			return ""
		}
		switch decl.Kind {
		case ir.DeclEnum:
			if decl.EnumBase != nil && decl.EnumBase.Name == "string" {
				return expr + ` == ""`
			}
			return expr + " == 0"
		case ir.DeclAlias:
			return unsetCond(decl.AliasTarget, expr, declByName)
		case ir.DeclInterface:
			return expr + " == nil"
		case ir.DeclStruct:
			return ""
		}
	}
	return ""
}
