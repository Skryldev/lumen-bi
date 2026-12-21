// Package semantic models the governed business layer: models over tables,
// bilingual dimensions and measures, derived measures via a safe DSL, joins,
// and publish/versioning. Pure domain — no imports beyond stdlib.
package semantic

import (
	"fmt"
	"time"
)

// FieldType classifies dimensions for operator availability and rendering.
type FieldType string

// Field types.
const (
	FieldString FieldType = "string"
	FieldNumber FieldType = "number"
	FieldBool   FieldType = "boolean"
	FieldTime   FieldType = "time"
)

// Aggregation functions allowed for measures.
type Aggregation string

// Supported aggregations.
const (
	AggSum           Aggregation = "sum"
	AggAvg           Aggregation = "avg"
	AggMin           Aggregation = "min"
	AggMax           Aggregation = "max"
	AggCount         Aggregation = "count"
	AggCountDistinct Aggregation = "count_distinct"
)

// ValidAgg reports whether the aggregation is supported.
func ValidAgg(a Aggregation) bool {
	switch a {
	case AggSum, AggAvg, AggMin, AggMax, AggCount, AggCountDistinct:
		return true
	}
	return false
}

// TimeGrain for time dimensions.
type TimeGrain string

// Time grains.
const (
	GrainHour    TimeGrain = "hour"
	GrainDay     TimeGrain = "day"
	GrainWeek    TimeGrain = "week"
	GrainMonth   TimeGrain = "month"
	GrainQuarter TimeGrain = "quarter"
	GrainYear    TimeGrain = "year"
)

// ValidGrain reports whether the grain is supported.
func ValidGrain(g TimeGrain) bool {
	switch g {
	case GrainHour, GrainDay, GrainWeek, GrainMonth, GrainQuarter, GrainYear:
		return true
	}
	return false
}

// Dimension maps a column (or safe expression) to a business-friendly field.
type Dimension struct {
	ID        string    `json:"id"`
	ModelID   string    `json:"model_id"`
	Name      string    `json:"name"`
	LabelEn   string    `json:"label_en"`
	LabelFa   string    `json:"label_fa"`
	Type      FieldType `json:"type"`
	Column    string    `json:"column"`
	Format    string    `json:"format,omitempty"`
	Hidden    bool      `json:"hidden,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Measure is an aggregation over a column, or a derived expression.
type Measure struct {
	ID        string      `json:"id"`
	ModelID   string      `json:"model_id"`
	Name      string      `json:"name"`
	LabelEn   string      `json:"label_en"`
	LabelFa   string      `json:"label_fa"`
	Agg       Aggregation `json:"agg,omitempty"`    // empty when derived
	Column    string      `json:"column,omitempty"` // required when agg set
	Format    string      `json:"format,omitempty"` // number|currency|percent
	Decimals  int         `json:"decimals,omitempty"`
	Filter    string      `json:"filter,omitempty"`  // reserved: safe filter DSL (Phase 5)
	Derived   string      `json:"derived,omitempty"` // expression DSL when agg empty
	Hidden    bool        `json:"hidden,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
}

// Validate checks measure integrity: aggregation needs column; derived needs
// a parseable expression; never both.
func (m Measure) Validate() error {
	if m.Agg == "" && m.Derived == "" {
		return fmt.Errorf("measure %q: needs either agg+column or derived expression", m.Name)
	}
	if m.Agg != "" && m.Derived != "" {
		return fmt.Errorf("measure %q: agg and derived are mutually exclusive", m.Name)
	}
	if m.Agg != "" {
		if !ValidAgg(m.Agg) {
			return fmt.Errorf("measure %q: unknown aggregation %q", m.Name, m.Agg)
		}
		if m.Agg != AggCount && m.Column == "" {
			return fmt.Errorf("measure %q: aggregation %q requires a column", m.Name, m.Agg)
		}
		return nil
	}
	// Derived measure: the expression must parse (ident references are
	// validated against known measures by the service layer).
	if _, err := ParseExpression(m.Derived); err != nil {
		return fmt.Errorf("measure %q: %w", m.Name, err)
	}
	return nil
}

// Join is one edge in the model graph.
type Join struct {
	ID          string `json:"id"`
	ModelID     string `json:"model_id"` // owning (from) model
	ToModelID   string `json:"to_model_id"`
	Type        string `json:"type"`        // left | inner
	Cardinality string `json:"cardinality"` // many_to_one | one_to_many | one_to_one
	FromColumn  string `json:"from_column"`
	ToColumn    string `json:"to_column"`
}

// Model is a business-friendly view over one table.
type Model struct {
	ID             string    `json:"id"`
	DataSourceID   string    `json:"data_source_id"`
	Name           string    `json:"name"` // unique per datasource
	TableSchema    string    `json:"table_schema"`
	TableName      string    `json:"table_name"`
	LabelEn        string    `json:"label_en"`
	LabelFa        string    `json:"label_fa"`
	Description    string    `json:"description,omitempty"`
	Hidden         bool      `json:"hidden,omitempty"`
	PrimaryKey     string    `json:"primary_key,omitempty"`
	DefaultTimeDim string    `json:"default_time_dimension,omitempty"` // dimension name
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// Version is one published, immutable snapshot of a model set.
type Version struct {
	ID           string    `json:"id"`
	DataSourceID string    `json:"data_source_id"`
	Number       int       `json:"number"`
	PublishedAt  time.Time `json:"published_at"`
	PublishedBy  string    `json:"published_by"`
	Payload      []byte    `json:"-"`
	PayloadHash  string    `json:"payload_hash"`
}
