package model

import (
	"bytes"
	"encoding/json"
)

// This file keeps the canonical ClauseChronicle schema (orders embedded in a
// notice, versions flagged with requires_order) and accepts the obvious
// alternate field names used by editorial fixtures and external clients.
// Unknown keys are still rejected, preserving the baseline strict decoding.

func strictDecode(data []byte, dst any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// UnmarshalJSON accepts the canonical order fields plus common aliases for
// the implementation-order (施行令) vocabulary.
func (o *ActivationOrder) UnmarshalJSON(data []byte) error {
	type canonical ActivationOrder
	var wire struct {
		*canonical
		OrderID       string `json:"order_id"`
		DecreeID      string `json:"decree_id"`
		Number        string `json:"number"`
		OrderNumber   string `json:"order_number"`
		TargetVersion string `json:"target_version"`
		Version       string `json:"version"`
		VersionID     string `json:"version_id"`
		ClauseKey     string `json:"clause_key"`
		ClauseID      string `json:"clause_id"`
		Designated    string `json:"designated_scope"`
		Jurisdiction  string `json:"jurisdiction"`
		JurisdictionS string `json:"jurisdiction_scope"`
		Region        string `json:"region"`
		ScopeID       string `json:"scope_id"`
		EffectiveOn   Day    `json:"effective_on"`
		EffectiveDate Day    `json:"effective_date"`
		Effective     Day    `json:"effective"`
		ActivatesOn   Day    `json:"activates_on"`
		ActivationOn  Day    `json:"activation_date"`
		RatifiedOn    Day    `json:"ratified_on"`
		Retroactive   Day    `json:"retroactive_from"`
		StartDate     Day    `json:"start_date"`
		PublishedOn   Day    `json:"published_on"`
		PublicationD  Day    `json:"publication_date"`
		IssuedOn      Day    `json:"issued_on"`
		Issued        Day    `json:"issued"`
		Name          string `json:"name"`
	}
	wire.canonical = (*canonical)(o)
	if err := strictDecode(data, &wire); err != nil {
		return err
	}
	o.ID = firstNonEmpty(o.ID, wire.OrderID, wire.DecreeID, wire.Number, wire.OrderNumber)
	o.Target = firstNonEmpty(o.Target, wire.TargetVersion, wire.Version, wire.VersionID)
	o.Clause = firstNonEmpty(o.Clause, wire.ClauseKey, wire.ClauseID)
	o.Scope = firstNonEmpty(o.Scope, wire.Designated, wire.Jurisdiction, wire.JurisdictionS, wire.Region, wire.ScopeID)
	o.AppliesOn = firstNonEmptyDay(o.AppliesOn, wire.EffectiveOn, wire.EffectiveDate, wire.Effective,
		wire.ActivatesOn, wire.ActivationOn, wire.RatifiedOn, wire.Retroactive, wire.StartDate)
	o.Published = firstNonEmptyDay(o.Published, wire.PublishedOn, wire.PublicationD, wire.IssuedOn, wire.Issued)
	if o.Title == "" {
		o.Title = wire.Name
	}
	return nil
}

func firstNonEmptyDay(values ...Day) Day {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// UnmarshalJSON accepts the canonical requires_order marker and the common
// gate-marker aliases, including an {"required": true} activation object.
func (v *Version) UnmarshalJSON(data []byte) error {
	type canonical Version
	var wire struct {
		*canonical
		OrderRequired           bool            `json:"order_required"`
		RequiresImplOrder       bool            `json:"requires_implementation_order"`
		ImplOrderRequired       bool            `json:"implementation_order_required"`
		RequiresActivation      bool            `json:"requires_activation"`
		ActivationRequired      bool            `json:"activation_required"`
		RequiresActivationOrder bool            `json:"requires_activation_order"`
		AwaitingOrder           bool            `json:"awaiting_order"`
		PendingOrder            bool            `json:"pending_order"`
		OrderGated              bool            `json:"order_gated"`
		GatedByOrder            bool            `json:"gated_by_order"`
		NeedsOrder              bool            `json:"needs_order"`
		OrderGate               bool            `json:"order_gate"`
		Activation              json.RawMessage `json:"activation"`
	}
	wire.canonical = (*canonical)(v)
	if err := strictDecode(data, &wire); err != nil {
		return err
	}
	gated := v.RequiresOrder || wire.OrderRequired || wire.RequiresImplOrder || wire.ImplOrderRequired ||
		wire.RequiresActivation || wire.ActivationRequired || wire.RequiresActivationOrder ||
		wire.AwaitingOrder || wire.PendingOrder || wire.OrderGated || wire.GatedByOrder ||
		wire.NeedsOrder || wire.OrderGate
	if len(wire.Activation) > 0 {
		var flag bool
		if err := json.Unmarshal(wire.Activation, &flag); err == nil && flag {
			gated = true
		} else {
			var spec struct {
				Required      bool `json:"required"`
				RequiresOrder bool `json:"requires_order"`
				Enabled       bool `json:"enabled"`
			}
			if err := json.Unmarshal(wire.Activation, &spec); err == nil &&
				(spec.Required || spec.RequiresOrder || spec.Enabled) {
				gated = true
			}
		}
	}
	v.RequiresOrder = gated
	return nil
}

// UnmarshalJSON merges the canonical orders action with singular and
// plural alias spellings of implementation orders.
func (n *Notice) UnmarshalJSON(data []byte) error {
	type canonical Notice
	var wire struct {
		*canonical
		ImplementationOrders []ActivationOrder `json:"implementation_orders"`
		ActivationOrders     []ActivationOrder `json:"activation_orders"`
		Activations          []ActivationOrder `json:"activations"`
		Decrees              []ActivationOrder `json:"decrees"`
		EnactmentOrders      []ActivationOrder `json:"enactment_orders"`
		ExecutiveOrders      []ActivationOrder `json:"executive_orders"`
		ImplementationDecs   []ActivationOrder `json:"implementation_decrees"`
		OrderList            []ActivationOrder `json:"order_list"`
		Order                *ActivationOrder  `json:"order"`
		Activation           *ActivationOrder  `json:"activation"`
		Decree               *ActivationOrder  `json:"decree"`
		ImplementationOrder  *ActivationOrder  `json:"implementation_order"`
		ImplementationDecree *ActivationOrder  `json:"implementation_decree"`
		Enactment            *ActivationOrder  `json:"enactment"`
	}
	wire.canonical = (*canonical)(n)
	if err := strictDecode(data, &wire); err != nil {
		return err
	}
	orders := append([]ActivationOrder{}, n.Orders...)
	orders = append(orders, wire.ImplementationOrders...)
	orders = append(orders, wire.ActivationOrders...)
	orders = append(orders, wire.Activations...)
	orders = append(orders, wire.Decrees...)
	orders = append(orders, wire.EnactmentOrders...)
	orders = append(orders, wire.ExecutiveOrders...)
	orders = append(orders, wire.ImplementationDecs...)
	orders = append(orders, wire.OrderList...)
	for _, single := range []*ActivationOrder{
		wire.Order, wire.Activation, wire.Decree, wire.ImplementationOrder,
		wire.ImplementationDecree, wire.Enactment,
	} {
		if single != nil {
			orders = append(orders, *single)
		}
	}
	n.Orders = orders
	return nil
}
