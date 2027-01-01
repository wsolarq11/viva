package base

// Search identifies a TextField as a search query to assistive technology. It
// does not add an icon, a clear action or key bindings: declare those with Icon,
// Action and OnKey. The field keeps its ordinary text, value and selection
// patterns. On Windows UI Automation it is an Edit control with ARIA role
// searchbox and localized control type search box.
func (b Box) Search() Box {
	n := b.N()
	if n.Kind != KindInput {
		panic("ui: Search is for a TextField")
	}
	inputs := WidgetsOf(b.f).GetInputs()
	inputs[n.Aux].Search = true
	return b
}
