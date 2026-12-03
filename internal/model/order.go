package model

import "strings"

// ActivationOrder is an implementation decree (施行令) that puts a
// published clause version into actual force. A version flagged with
// RequiresOrder stays dormant until a visible order targets it.
//
// The order designates one jurisdiction (Scope). It activates the target
// version for that jurisdiction and every subordinate location in its
// lineage; sibling or ancestor jurisdictions keep the previous answer.
// AppliesOn is the operative start and may predate the order's publication
// when the order ratifies (追认既往) an earlier state of affairs.
type ActivationOrder struct {
	ID        string `json:"id"`
	Target    string `json:"target"`
	Clause    string `json:"clause,omitempty"`
	Scope     string `json:"scope"`
	AppliesOn Day    `json:"applies_on"`
	Published Day    `json:"published,omitempty"`
	Title     string `json:"title,omitempty"`
}

// Validate checks the order's own identity and dates. Cross-document
// correspondence with the target version is checked by the publisher.
func (o ActivationOrder) Validate() error {
	if o.ID != "" && !Key(o.ID) {
		return Invalid("invalid implementation order id %q", o.ID)
	}
	if !Key(o.Target) {
		return Invalid("implementation order %q targets an invalid version %q", o.ID, o.Target)
	}
	if o.Clause != "" && !Key(o.Clause) {
		return Invalid("implementation order %q names an invalid clause %q", o.ID, o.Clause)
	}
	if len(Lineage(o.Scope)) == 0 {
		return Invalid("implementation order %q designates unknown jurisdiction %q", o.ID, o.Scope)
	}
	if !o.AppliesOn.Valid() {
		return Invalid("implementation order %q requires a valid applies_on date", o.ID)
	}
	if o.Published != "" && !o.Published.Valid() {
		return Invalid("implementation order %q has an invalid publication date", o.ID)
	}
	if len(strings.TrimSpace(o.Title)) > 200 {
		return Invalid("implementation order %q has a title over 200 bytes", o.ID)
	}
	return nil
}

// PublicDay returns the day the order became public knowledge. Embedded
// orders normally inherit the containing notice's publication date; an
// explicit per-order date overrides it.
func (o ActivationOrder) PublicDay(fallback Day) Day {
	if o.Published != "" {
		return o.Published
	}
	return fallback
}
