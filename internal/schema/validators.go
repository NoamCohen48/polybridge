package schema

import (
	"context"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
)

// category is what a validator kind can apply to.
type category int

const (
	catOther category = iota
	catString
	catNumber
	catCollection
)

func (c category) String() string {
	switch c {
	case catString:
		return "string"
	case catNumber:
		return "number"
	case catCollection:
		return "list, set or map"
	}
	return "this type"
}

// categoryOf an attribute: its primitive type, or collection for lists, sets
// and maps (nested or not).
func categoryOf(a *pbv1.Attribute) category {
	if n := a.GetNested(); n != nil {
		if n.Nesting == pbv1.NestedAttributes_NESTING_SINGLE {
			return catOther
		}
		return catCollection
	}
	switch k := a.GetType().GetKind().(type) {
	case *pbv1.Type_Primitive_:
		switch k.Primitive {
		case pbv1.Type_PRIMITIVE_STRING:
			return catString
		case pbv1.Type_PRIMITIVE_NUMBER:
			return catNumber
		}
	case *pbv1.Type_List, *pbv1.Type_Set, *pbv1.Type_Map:
		return catCollection
	}
	return catOther
}

// check is one compiled validator. It implements the framework validator
// interfaces for every type it can apply to; build() only attaches it where
// its category matches.
type check struct {
	desc      string
	sensitive bool
	// problem returns "" when the value is fine, otherwise what is wrong,
	// phrased to follow "Attribute <path> ", e.g. "must be at most 5".
	problem func(v attr.Value) string
	// each, when set, makes this a collection check that runs these checks on
	// every element, reporting at the element's path.
	each []check
}

var (
	_ validator.String = check{}
	_ validator.Number = check{}
	_ validator.List   = check{}
	_ validator.Set    = check{}
	_ validator.Map    = check{}
)

func (c check) Description(context.Context) string         { return c.desc }
func (c check) MarkdownDescription(context.Context) string { return c.desc }

func (c check) run(p path.Path, v attr.Value, d *diag.Diagnostics) {
	if v.IsNull() || v.IsUnknown() {
		return
	}
	if c.each != nil {
		c.runEach(p, v, d)
		return
	}
	if msg := c.problem(v); msg != "" {
		d.AddAttributeError(p, "Invalid Attribute Value", fmt.Sprintf("Attribute %s %s", Readable(p), msg))
	}
}

func (c check) runEach(p path.Path, v attr.Value, d *diag.Diagnostics) {
	one := func(ep path.Path, label string, e attr.Value) {
		if e.IsNull() || e.IsUnknown() {
			return
		}
		for _, inner := range c.each {
			if msg := inner.problem(e); msg != "" {
				d.AddAttributeError(ep, "Invalid Attribute Value", fmt.Sprintf("Attribute %s %s", label, msg))
			}
		}
	}
	switch x := v.(type) {
	case types.List:
		for i, e := range x.Elements() {
			ep := p.AtListIndex(i)
			one(ep, Readable(ep), e)
		}
	case types.Set:
		for _, e := range x.Elements() {
			one(p.AtSetValue(e), "element of "+Readable(p), e) // set elements have no index
		}
	case types.Map:
		elems := x.Elements()
		keys := make([]string, 0, len(elems))
		for k := range elems {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			ep := p.AtMapKey(k)
			one(ep, Readable(ep), elems[k])
		}
	}
}

// Readable formats a path like rules[0].port or tags["env"]. Set elements are
// identified by their whole value, which is noise in a message, so they are
// left out: acl.access.
func Readable(p path.Path) string {
	var b strings.Builder
	for _, s := range p.Steps() {
		switch st := s.(type) {
		case path.PathStepAttributeName:
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			b.WriteString(string(st))
		case path.PathStepElementKeyInt:
			fmt.Fprintf(&b, "[%d]", int64(st))
		case path.PathStepElementKeyString:
			fmt.Fprintf(&b, "[%q]", string(st))
		}
	}
	return b.String()
}

func (c check) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	c.run(req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (c check) ValidateNumber(_ context.Context, req validator.NumberRequest, resp *validator.NumberResponse) {
	c.run(req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (c check) ValidateList(_ context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	c.run(req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (c check) ValidateSet(_ context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	c.run(req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (c check) ValidateMap(_ context.Context, req validator.MapRequest, resp *validator.MapResponse) {
	c.run(req.Path, req.ConfigValue, &resp.Diagnostics)
}

// got formats the offending value for a message, unless it is sensitive.
func (c check) got(s string) string {
	if c.sensitive {
		return ""
	}
	return ", got: " + s
}

// compile turns the wire validators of an attribute into checks, rejecting
// kinds that don't fit its type and invalid bounds or patterns.
func compile(a *pbv1.Attribute, s scope) ([]check, error) {
	vs, evs := a.GetValidators(), a.GetElementValidators()
	if len(vs) == 0 && len(evs) == 0 {
		return nil, nil
	}
	if !a.Required && !a.Optional {
		return nil, fmt.Errorf("attribute %s: validators only apply to configurable (required or optional) attributes", s.path)
	}
	out, err := compileAll(vs, categoryOf(a), a.Sensitive, s.path, "validator", "attributes")
	if err != nil {
		return nil, err
	}
	if len(evs) > 0 {
		elem := elementCategory(a)
		if elem == catOther {
			return nil, fmt.Errorf("attribute %s: element validators apply to lists, sets and maps of strings or numbers", s.path)
		}
		each, err := compileAll(evs, elem, a.Sensitive, s.path, "element validator", "elements")
		if err != nil {
			return nil, err
		}
		descs := make([]string, len(each))
		for i, c := range each {
			descs[i] = c.desc
		}
		out = append(out, check{desc: "each element: " + strings.Join(descs, "; "), each: each})
	}
	return out, nil
}

func compileAll(vs []*pbv1.Validator, cat category, sensitive bool, at, what, noun string) ([]check, error) {
	out := make([]check, 0, len(vs))
	for i, v := range vs {
		c, want, err := compileOne(v, sensitive)
		if err != nil {
			return nil, fmt.Errorf("attribute %s: %s %d: %w", at, what, i, err)
		}
		if want != cat {
			return nil, fmt.Errorf("attribute %s: %s %d (%s) applies to %s %s", at, what, i, kindName(v), want, noun)
		}
		out = append(out, c)
	}
	return out, nil
}

// elementCategory is the category of the elements of a list, set or map of a
// primitive type; catOther for anything else (including nested attributes).
func elementCategory(a *pbv1.Attribute) category {
	var elem *pbv1.Type
	switch k := a.GetType().GetKind().(type) {
	case *pbv1.Type_List:
		elem = k.List
	case *pbv1.Type_Set:
		elem = k.Set
	case *pbv1.Type_Map:
		elem = k.Map
	default:
		return catOther
	}
	if c := categoryOf(&pbv1.Attribute{Kind: &pbv1.Attribute_Type{Type: elem}}); c == catString || c == catNumber {
		return c
	}
	return catOther
}

func kindName(v *pbv1.Validator) string {
	switch v.GetKind().(type) {
	case *pbv1.Validator_Length_:
		return "length"
	case *pbv1.Validator_Pattern_:
		return "pattern"
	case *pbv1.Validator_OneOf_:
		return "one_of"
	case *pbv1.Validator_Range_:
		return "range"
	case *pbv1.Validator_Integer_:
		return "integer"
	case *pbv1.Validator_Size_:
		return "size"
	}
	return "unset"
}

func compileOne(v *pbv1.Validator, sensitive bool) (check, category, error) {
	c := check{sensitive: sensitive}
	switch k := v.GetKind().(type) {
	case *pbv1.Validator_Length_:
		lo, hi, err := bounds(k.Length.Min, k.Length.Max)
		if err != nil {
			return c, 0, err
		}
		c.desc = "length " + boundsText(lo, hi, "character")
		c.problem = func(v attr.Value) string {
			s := v.(basetypes.StringValue).ValueString()
			if n := int64(utf8.RuneCountInString(s)); outside(n, lo, hi) {
				return fmt.Sprintf("must be %s long%s", boundsText(lo, hi, "character"), c.got(strconv.FormatInt(n, 10)))
			}
			return ""
		}
		return c, catString, nil

	case *pbv1.Validator_Pattern_:
		re, err := regexp.Compile(k.Pattern.Regex)
		if err != nil {
			return c, 0, fmt.Errorf("pattern %q: %w", k.Pattern.Regex, err)
		}
		msg := k.Pattern.Message
		if msg == "" {
			msg = fmt.Sprintf("must match the regular expression %q", k.Pattern.Regex)
		}
		c.desc = msg
		c.problem = func(v attr.Value) string {
			s := v.(basetypes.StringValue).ValueString()
			if !re.MatchString(s) {
				return msg + c.got(strconv.Quote(s))
			}
			return ""
		}
		return c, catString, nil

	case *pbv1.Validator_OneOf_:
		vals := k.OneOf.Values
		if len(vals) == 0 {
			return c, 0, fmt.Errorf("one_of needs at least one value")
		}
		quoted := make([]string, len(vals))
		allowed := map[string]bool{}
		for i, x := range vals {
			quoted[i] = strconv.Quote(x)
			allowed[x] = true
		}
		c.desc = "one of " + strings.Join(quoted, ", ")
		c.problem = func(v attr.Value) string {
			s := v.(basetypes.StringValue).ValueString()
			if !allowed[s] {
				return "must be one of: " + strings.Join(quoted, ", ") + c.got(strconv.Quote(s))
			}
			return ""
		}
		return c, catString, nil

	case *pbv1.Validator_Range_:
		lo, err := decimal(k.Range.Min)
		if err != nil {
			return c, 0, fmt.Errorf("range min: %w", err)
		}
		hi, err := decimal(k.Range.Max)
		if err != nil {
			return c, 0, fmt.Errorf("range max: %w", err)
		}
		if lo == nil && hi == nil {
			return c, 0, fmt.Errorf("range needs min, max or both")
		}
		if lo != nil && hi != nil && lo.Cmp(hi) > 0 {
			return c, 0, fmt.Errorf("range min %s is greater than max %s", k.Range.Min, k.Range.Max)
		}
		text := rangeText(k.Range.Min, k.Range.Max)
		c.desc = "value " + text
		c.problem = func(v attr.Value) string {
			n := v.(basetypes.NumberValue).ValueBigFloat()
			if (lo != nil && n.Cmp(lo) < 0) || (hi != nil && n.Cmp(hi) > 0) {
				return "must be " + text + c.got(n.Text('g', -1))
			}
			return ""
		}
		return c, catNumber, nil

	case *pbv1.Validator_Integer_:
		c.desc = "a whole number"
		c.problem = func(v attr.Value) string {
			n := v.(basetypes.NumberValue).ValueBigFloat()
			if !n.IsInt() {
				return "must be a whole number" + c.got(n.Text('g', -1))
			}
			return ""
		}
		return c, catNumber, nil

	case *pbv1.Validator_Size_:
		lo, hi, err := bounds(k.Size.Min, k.Size.Max)
		if err != nil {
			return c, 0, err
		}
		c.desc = "size " + boundsText(lo, hi, "element")
		c.problem = func(v attr.Value) string {
			var n int
			switch x := v.(type) {
			case types.List:
				n = len(x.Elements())
			case types.Set:
				n = len(x.Elements())
			case types.Map:
				n = len(x.Elements())
			}
			if outside(int64(n), lo, hi) {
				return fmt.Sprintf("must contain %s%s", boundsText(lo, hi, "element"), c.got(strconv.Itoa(n)))
			}
			return ""
		}
		return c, catCollection, nil
	}
	return c, 0, fmt.Errorf("validator has no kind set")
}

func bounds(lo, hi *int64) (*int64, *int64, error) {
	switch {
	case lo == nil && hi == nil:
		return nil, nil, fmt.Errorf("set min, max or both")
	case lo != nil && *lo < 0, hi != nil && *hi < 0:
		return nil, nil, fmt.Errorf("bounds cannot be negative")
	case lo != nil && hi != nil && *lo > *hi:
		return nil, nil, fmt.Errorf("min %d is greater than max %d", *lo, *hi)
	}
	return lo, hi, nil
}

func outside(n int64, lo, hi *int64) bool {
	return (lo != nil && n < *lo) || (hi != nil && n > *hi)
}

func boundsText(lo, hi *int64, unit string) string {
	units := func(n int64) string {
		if n == 1 {
			return unit
		}
		return unit + "s"
	}
	switch {
	case lo != nil && hi != nil && *lo == *hi:
		return fmt.Sprintf("exactly %d %s", *lo, units(*lo))
	case lo != nil && hi != nil:
		return fmt.Sprintf("between %d and %d %s", *lo, *hi, units(*hi))
	case lo != nil:
		return fmt.Sprintf("at least %d %s", *lo, units(*lo))
	default:
		return fmt.Sprintf("at most %d %s", *hi, units(*hi))
	}
}

func rangeText(lo, hi string) string {
	switch {
	case lo != "" && hi != "":
		return fmt.Sprintf("between %s and %s", lo, hi)
	case lo != "":
		return "at least " + lo
	default:
		return "at most " + hi
	}
}

func decimal(s string) (*big.Float, error) {
	if s == "" {
		return nil, nil
	}
	f, _, err := big.ParseFloat(s, 10, 512, big.ToNearestEven)
	if err != nil {
		return nil, fmt.Errorf("%q is not a decimal number", s)
	}
	return f, nil
}

// as converts checks to one framework validator interface.
func as[T any](cs []check) []T {
	if len(cs) == 0 {
		return nil
	}
	out := make([]T, len(cs))
	for i, c := range cs {
		out[i] = any(c).(T)
	}
	return out
}
