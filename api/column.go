package api

import (
	"fmt"
	"reflect"
)

// ColumnDef defines a table column's schema and display properties.
// Order is determined by array position when returned from TableProvider.Columns().
type ColumnDef struct {
	Name           string
	Label          string
	Kind           string
	Style          string
	HeaderStyle    string
	Type           string
	Format         string
	Unit           string
	FilterKey      string
	SortKey        string
	FormatOptions  map[string]string
	MaxWidth       int
	MinWidthPixels int
	MaxWidthPixels int
	Grow           bool
	Hidden         bool
	DefaultHidden  bool
}

// DisplayLabel returns Label if set, otherwise prettifies Name.
func (c ColumnDef) DisplayLabel() string {
	if c.Label != "" {
		return c.Label
	}
	return PrettifyFieldName(c.Name)
}

// ColumnBuilder provides a fluent API for constructing ColumnDef instances.
type ColumnBuilder struct {
	col ColumnDef
}

// Column creates a new column builder with the given field name.
func Column(name string) *ColumnBuilder {
	return &ColumnBuilder{col: ColumnDef{Name: name}}
}

// Label sets the display label for the column header.
func (b *ColumnBuilder) Label(label string) *ColumnBuilder {
	b.col.Label = label
	return b
}

// Kind sets the semantic UI column kind (for example timestamp, tags, or
// status). Unlike Type/Format, Kind controls table interaction and rendering
// behavior rather than value coercion.
func (b *ColumnBuilder) Kind(kind string) *ColumnBuilder {
	b.col.Kind = kind
	return b
}

// Style sets the Tailwind CSS classes for cell content.
func (b *ColumnBuilder) Style(style string) *ColumnBuilder {
	b.col.Style = style
	return b
}

// HeaderStyle sets the Tailwind CSS classes for the column header.
func (b *ColumnBuilder) HeaderStyle(style string) *ColumnBuilder {
	b.col.HeaderStyle = style
	return b
}

// Type sets the data type hint (string, int, float, date, etc.).
func (b *ColumnBuilder) Type(typ string) *ColumnBuilder {
	b.col.Type = typ
	return b
}

// Format sets the format type (currency, date, bytes, etc.).
func (b *ColumnBuilder) Format(format string) *ColumnBuilder {
	b.col.Format = format
	return b
}

// Unit sets the numeric display unit (for example percentunit, bytes, or ms).
// Unit formatting takes precedence over Format when both are present.
func (b *ColumnBuilder) Unit(unit string) *ColumnBuilder {
	b.col.Unit = unit
	return b
}

// FilterKey binds this output column to a server-side filter parameter.
func (b *ColumnBuilder) FilterKey(key string) *ColumnBuilder {
	b.col.FilterKey = key
	return b
}

// SortKey binds this output column to a public server-side sort key.
func (b *ColumnBuilder) SortKey(key string) *ColumnBuilder {
	b.col.SortKey = key
	return b
}

// FormatOption adds a single format option key-value pair.
func (b *ColumnBuilder) FormatOption(key, value string) *ColumnBuilder {
	if b.col.FormatOptions == nil {
		b.col.FormatOptions = make(map[string]string)
	}
	b.col.FormatOptions[key] = value
	return b
}

// MaxWidth sets the maximum display width in characters. It truncates the cell
// text everywhere and, in the browser, also bounds the table column itself
// (PrettyField.MaxWidthChars). When MaxWidthPixels is set too, the narrower
// bound wins.
func (b *ColumnBuilder) MaxWidth(width int) *ColumnBuilder {
	b.col.MaxWidth = width
	return b
}

// MinWidthPixels sets the minimum browser table-column width in pixels.
func (b *ColumnBuilder) MinWidthPixels(width int) *ColumnBuilder {
	b.col.MinWidthPixels = width
	return b
}

// MaxWidthPixels sets the maximum browser table-column width in pixels.
func (b *ColumnBuilder) MaxWidthPixels(width int) *ColumnBuilder {
	b.col.MaxWidthPixels = width
	return b
}

// Grow lets the browser column absorb the table's leftover width instead of
// asking for its content's width, so a long text column (a SQL statement)
// stops pushing the other columns past the viewport. MinWidthPixels keeps it
// readable and MaxWidthPixels bounds its share.
func (b *ColumnBuilder) Grow() *ColumnBuilder {
	b.col.Grow = true
	return b
}

// Hidden removes the column from the table schema: its values ride along only
// as row metadata (row identity, raw filter values), so no column picker can
// offer it. Hidden wins over DefaultHidden.
func (b *ColumnBuilder) Hidden() *ColumnBuilder {
	b.col.Hidden = true
	return b
}

// DefaultHidden keeps the column in the table schema but starts it hidden, so a
// UI column picker can offer it. Unlike Hidden, the column is still listed.
func (b *ColumnBuilder) DefaultHidden() *ColumnBuilder {
	b.col.DefaultHidden = true
	return b
}

// Build returns the constructed ColumnDef.
func (b *ColumnBuilder) Build() ColumnDef {
	return b.col
}

// TableProvider is the interface for types that can represent themselves as table rows.
// Column order is determined by the slice order returned from Columns().
type TableProvider interface {
	// Columns returns the column schema in display order.
	Columns() []ColumnDef

	// Row returns the raw data for this item as a map of column name to value.
	// Values are rendered using Text{}.Add(value).
	Row() map[string]any
}

// TableCell separates a cell's rendered value from the raw scalar used by
// filtering and sorting. Use it when presentation changes the value's shape,
// such as a styled human duration whose filter value must remain milliseconds.
type TableCell struct {
	Value       any
	FilterValue any
}

// DetailProvider is an optional interface for TableProvider types that supply
// expandable detail content per row. Return nil to indicate no detail.
type DetailProvider interface {
	RowDetail() Textable
}

// NewEmptyTable builds a header-only TextTable from column definitions, with no
// rows. It is the shared schema-building step for NewTableFrom, and lets empty
// result sets still render the table chrome (headers) instead of collapsing to
// a "No data" placeholder.
func NewEmptyTable(columns []ColumnDef) TextTable {
	table := TextTable{}
	for _, col := range columns {
		if col.Hidden {
			continue
		}
		table.Headers = append(table.Headers, Text{Content: col.DisplayLabel(), Style: col.HeaderStyle})
		table.FieldNames = append(table.FieldNames, col.Name)

		// The cell style keeps truncating the text for renderers with no table
		// column to bound (terminal, markdown, tui); the browser also gets
		// MaxWidthChars so the column itself stops at the same width.
		style := col.Style
		if col.MaxWidth > 0 {
			style = fmt.Sprintf("%s max-w-[%dch] truncate", style, col.MaxWidth)
		}

		table.Columns = append(table.Columns, PrettyField{
			Name:          col.Name,
			Label:         col.DisplayLabel(),
			Kind:          col.Kind,
			Style:         style,
			LabelStyle:    col.HeaderStyle,
			Type:          col.Type,
			Format:        col.Format,
			Unit:          col.Unit,
			FilterKey:     col.FilterKey,
			SortKey:       col.SortKey,
			MinWidth:      col.MinWidthPixels,
			MaxWidth:      col.MaxWidthPixels,
			MaxWidthChars: col.MaxWidth,
			Grow:          col.Grow,
			FormatOptions: col.FormatOptions,
			DefaultHidden: col.DefaultHidden,
		})
	}
	return table
}

// NewTableFrom creates a TextTable from a slice of TableProvider items.
func NewTableFrom[T TableProvider](items []T, options ...TableOptions) TextTable {
	if len(items) == 0 {
		rowType := reflect.TypeFor[T]()
		// An interface type parameter has no concrete zero value to read
		// Columns() from — asserting a nil interface would panic. Render a
		// schema-less empty table instead.
		if rowType.Kind() == reflect.Interface {
			return NewEmptyTable(nil)
		}
		zero := zeroTableProvider(rowType)
		columns := MustMergeSortableColumns(rowType, zero.Columns())
		return NewEmptyTable(columns)
	}

	providers := make([]TableProvider, len(items))
	for i := range items {
		providers[i] = items[i]
	}
	return newTableFromProviders(providers, reflect.TypeOf(items[0]), options...)
}

// convertToTextable converts any value to a Textable for table cells.
func convertToTextable(val any) Textable {
	if val == nil {
		return Text{}
	}

	switch v := val.(type) {
	case PrettyShort:
		return v.PrettyShort()
	case Textable:
		return v
	case Pretty:
		return v.Pretty()
	default:
		return Human(v)
	}
}
