package windows

import (
	"github.com/vivaui/viva/internal/platform"
	"testing"
)

func TestUIASearchPurposePropertiesAndEditingPatterns(t *testing.T) {
	node := platform.AccessibilityNode{Role: platform.A11yRoleTextField, Search: true, Value: "query"}
	if controlTypeForNode(node) != uiaEditControlType || !node.Patterns().Has(platform.PatternValue|platform.PatternText) {
		t.Fatal("search lost native Edit/Text/Value semantics")
	}
	for property, want := range map[int32]string{uiaLocalizedControlTypeProperty: "search box", uiaAriaRoleProperty: "searchbox"} {
		value, ok := propertyVariant(property, node)
		if !ok {
			t.Fatalf("missing property %d", property)
		}
		if value.Type != variantBSTR || utf16Pointer(uintptr(value.Value)) != want {
			t.Errorf("property %d=%+v want %q", property, value, want)
		}
		clearVariant(&value)
		ordinary := node
		ordinary.Search = false
		if value, ok := propertyVariant(property, ordinary); ok {
			clearVariant(&value)
			t.Errorf("plain field acquired search property %d", property)
		}
		button := node
		button.Role = platform.A11yRoleButton
		if value, ok := propertyVariant(property, button); ok {
			clearVariant(&value)
			t.Errorf("non-field acquired search property %d", property)
		}
	}
	old := node
	old.Search = false
	changes := appendPropertyChanges(nil, &uiaProvider{}, old, node)
	if len(changes) != 2 || changes[0].property != uiaLocalizedControlTypeProperty || changes[1].property != uiaAriaRoleProperty {
		t.Fatalf("search property changes=%+v", changes)
	}
}
