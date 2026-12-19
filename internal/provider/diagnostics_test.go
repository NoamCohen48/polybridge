package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	pbv1 "github.com/NoamCohen48/polybridge/gen/go/polybridge/v1"
)

func TestToFrameworkPath(t *testing.T) {
	rule := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"port": tftypes.Number}}
	typ := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"tags":  tftypes.Set{ElementType: tftypes.String},
		"rules": tftypes.Set{ElementType: rule},
		"items": tftypes.List{ElementType: rule},
		"meta":  tftypes.Map{ElementType: tftypes.List{ElementType: tftypes.String}},
	}}
	attr := func(n string) *pbv1.Path_Step {
		return &pbv1.Path_Step{Step: &pbv1.Path_Step_Attribute{Attribute: n}}
	}
	idx := func(i int64) *pbv1.Path_Step { return &pbv1.Path_Step{Step: &pbv1.Path_Step_Index{Index: i}} }
	key := func(k string) *pbv1.Path_Step { return &pbv1.Path_Step{Step: &pbv1.Path_Step_Key{Key: k}} }

	for name, tc := range map[string]struct {
		steps []*pbv1.Path_Step
		want  path.Path
	}{
		"set element stops at the set":         {[]*pbv1.Path_Step{attr("tags"), idx(2)}, path.Root("tags")},
		"attribute in set element":             {[]*pbv1.Path_Step{attr("rules"), idx(0), attr("port")}, path.Root("rules")},
		"list element keeps the index":         {[]*pbv1.Path_Step{attr("items"), idx(1), attr("port")}, path.Root("items").AtListIndex(1).AtName("port")},
		"map then list":                        {[]*pbv1.Path_Step{attr("meta"), key("a"), idx(3)}, path.Root("meta").AtMapKey("a").AtListIndex(3)},
		"unknown attribute falls back to list": {[]*pbv1.Path_Step{attr("nope"), idx(0)}, path.Root("nope").AtListIndex(0)},
	} {
		got, ok := toFrameworkPath(&pbv1.Path{Steps: tc.steps}, typ)
		if !ok || !got.Equal(tc.want) {
			t.Errorf("%s: got %s (ok=%v), want %s", name, got, ok, tc.want)
		}
	}
	if _, ok := toFrameworkPath(&pbv1.Path{Steps: []*pbv1.Path_Step{idx(0)}}, typ); ok {
		t.Error("path starting with an index should not convert")
	}
}
