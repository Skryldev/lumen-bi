package http

import (
	"encoding/json"

	"github.com/lumenbi/backend/internal/app"
	"github.com/lumenbi/backend/internal/domain/semantic"
)

type appModelSet = app.ModelSet
type appPublishedSet = app.PublishedSet
type semanticModel = semantic.Model
type semanticDimension = semantic.Dimension
type semanticMeasure = semantic.Measure
type semanticJoin = semantic.Join

// The semantic domain types carry JSON tags identical to the generated
// payload schemas (ADR-0002 single-contract policy), so the mapping is a
// JSON round-trip: typed in domain, typed out for transport, no drift.

func jsonRoundtrip[From any, To any](from From) (To, error) {
	raw, err := json.Marshal(from)
	if err != nil {
		var zero To
		return zero, err
	}
	var out To
	if err := json.Unmarshal(raw, &out); err != nil {
		var zero To
		return zero, err
	}
	return out, nil
}

// toGeneratedModelSet maps the domain type to its transport schema.
func toGeneratedModelSet(set *appModelSet) (ModelSet, error) {
	return jsonRoundtrip[*appModelSet, ModelSet](set)
}

// toGeneratedPublishedSet maps the domain type to its transport schema.
func toGeneratedPublishedSet(set *appPublishedSet) (PublishedSet, error) {
	return jsonRoundtrip[*appPublishedSet, PublishedSet](set)
}

// toGeneratedModel maps the domain type to its transport schema.
func toGeneratedModel(m semanticModel) (SemanticModel, error) {
	return jsonRoundtrip[semanticModel, SemanticModel](m)
}

// toGeneratedDimension maps the domain type to its transport schema.
func toGeneratedDimension(d semanticDimension) (SemanticDimension, error) {
	return jsonRoundtrip[semanticDimension, SemanticDimension](d)
}

// toGeneratedMeasure maps the domain type to its transport schema.
func toGeneratedMeasure(m semanticMeasure) (SemanticMeasure, error) {
	return jsonRoundtrip[semanticMeasure, SemanticMeasure](m)
}

// toGeneratedJoin maps the domain type to its transport schema.
func toGeneratedJoin(j semanticJoin) (SemanticJoin, error) {
	return jsonRoundtrip[semanticJoin, SemanticJoin](j)
}
