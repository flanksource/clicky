package collection

import (
	"crypto/sha256"
	"encoding"
	"encoding/hex"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flanksource/clicky/cache/collection/textindex"
)

// Index is a derived index: Values are the strings a record is filed under,
// and a non-nil Sort makes it the collection's order (and its L2 membership
// score). Version names the extractor's logic: change it whenever Values or
// Sort would file existing records differently, which discards persisted
// snapshots.
type Index[T any] struct {
	Name    string
	Version string
	Values  func(T) []string
	Sort    func(T) float64
}

// A struct field declares an index with `index:"name[,multi][,sort]"`.
// name "-" or empty takes the field's json name. multi files a slice's
// elements one by one; sort orders records by the field, which must be a
// time.Time or a number. Every other field kind is filed under its string
// form: a string, a number, a bool, or a fmt.Stringer/TextMarshaler.
const indexTag = "index"

var (
	timeType      = reflect.TypeFor[time.Time]()
	stringerType  = reflect.TypeFor[fmt.Stringer]()
	marshalerType = reflect.TypeFor[encoding.TextMarshaler]()
)

type indexSet[T any] struct {
	equality []Index[T]
	sort     *Index[T]
	anchor   *Anchor[T]
	ref      *Reference[T]
	text     []TextField[T]
	adapters []textindex.Adapter
	// sortPath and refPath are the struct fields tags declared them on.
	sortPath, refPath []int
	hash              string
}

func buildIndexes[T any](explicit []Index[T], expiry *Anchor[T]) (indexSet[T], error) {
	tags, err := taggedFields[T]()
	if err != nil {
		return indexSet[T]{}, err
	}
	tagged, anchors := tags.indexes, tags.anchors
	if expiry != nil {
		anchors = append(anchors, expiry)
	}
	if len(anchors) > 1 {
		return indexSet[T]{}, fmt.Errorf("collection: %d expiry anchors are declared (cache tags and Options.Expiry); a collection has one", len(anchors))
	}
	set := indexSet[T]{}
	if len(anchors) == 1 {
		if err := anchors[0].validate(); err != nil {
			return indexSet[T]{}, err
		}
		set.anchor = anchors[0]
	}
	seen := map[string]bool{}
	for _, index := range append(tagged, explicit...) {
		if index.Name == "" || seen[index.Name] {
			return indexSet[T]{}, fmt.Errorf("collection: index %q is unnamed or declared twice", index.Name)
		}
		seen[index.Name] = true
		switch {
		case index.Sort != nil && set.sort != nil:
			return indexSet[T]{}, fmt.Errorf("collection: indexes %q and %q both declare the sort order", set.sort.Name, index.Name)
		case index.Sort != nil:
			set.sort = &index
		case index.Values == nil:
			return indexSet[T]{}, fmt.Errorf("collection: index %q has neither values nor a sort", index.Name)
		default:
			set.equality = append(set.equality, index)
		}
	}
	set.sortPath, set.text = tags.sortPath, tags.text
	if err := set.declareRefs(tags.refs...); err != nil {
		return indexSet[T]{}, err
	}
	set.hash = set.schemaHash()
	return set, nil
}

// declareRefs sets the ranking field; a collection declares at most one, by
// tag or by Options.Ref.
func (s *indexSet[T]) declareRefs(refs ...*Reference[T]) error {
	for _, ref := range refs {
		if s.ref != nil {
			return fmt.Errorf("collection: ref %q and %q are both declared (cache tags and Options.Ref); a collection ranks by one", s.ref.name, ref.name)
		}
		if ref.at == nil {
			return fmt.Errorf("collection: ref %q has no time function", ref.name)
		}
		s.ref, s.refPath = ref, ref.path
	}
	s.hash = s.schemaHash()
	return nil
}

// sortIsRef reports that the sort index is the ref field, so records ordered
// newest first by it are ordered by a bound on their last_ref.
func (s indexSet[T]) sortIsRef() bool {
	return s.sort != nil && s.ref != nil && s.sortPath != nil && slices.Equal(s.sortPath, s.refPath)
}

func (s indexSet[T]) schemaHash() string {
	var parts []string
	for _, index := range s.equality {
		parts = append(parts, "eq:"+index.Name+"@"+index.Version)
	}
	if s.sort != nil {
		parts = append(parts, "sort:"+s.sort.Name+"@"+s.sort.Version)
	}
	if a := s.anchor; a != nil {
		parts = append(parts, "expiry:"+a.name+"@"+a.ttl.L1.String()+","+a.ttl.L2.String())
	}
	if s.ref != nil {
		parts = append(parts, "ref:"+s.ref.name)
	}
	for _, field := range s.text {
		parts = append(parts, fmt.Sprintf("text:%s@%s,%t,%t", field.Name, field.Version, field.Title, field.Whole))
	}
	slices.Sort(parts)
	parts = append(parts, reflect.TypeFor[T]().String())
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// values files a record under each equality index.
func (s indexSet[T]) values(value T) map[string][]string {
	out := make(map[string][]string, len(s.equality))
	for _, index := range s.equality {
		if filed := index.Values(value); len(filed) != 0 {
			out[index.Name] = filed
		}
	}
	return out
}

func (s indexSet[T]) score(value T) float64 {
	if s.sort == nil {
		return 0
	}
	return s.sort.Sort(value)
}

// memberScore is a record's score in its scope's L2 membership set: its
// expiry anchor in unix milliseconds when the collection has one, so a time
// range reads the set by score, else its sort score.
func (s indexSet[T]) memberScore(value T) float64 {
	if s.anchor != nil {
		return float64(s.anchor.at(value).UnixMilli())
	}
	return s.score(value)
}

// has reports whether name is an equality index.
func (s indexSet[T]) has(name string) bool {
	return slices.ContainsFunc(s.equality, func(index Index[T]) bool { return index.Name == name })
}

// tagged is what a record type's `index:`, `cache:` and `search:` tags declare.
type tagged[T any] struct {
	indexes  []Index[T]
	anchors  []*Anchor[T]
	refs     []*Reference[T]
	text     []TextField[T]
	sortPath []int
}

// taggedFields reads the indexes `index:` tags declare, the expiry anchors
// and ref `cache:` tags declare and the texts `search:` tags declare.
func taggedFields[T any]() (tagged[T], error) {
	root := reflect.TypeFor[T]()
	for root.Kind() == reflect.Pointer {
		root = root.Elem()
	}
	var out tagged[T]
	if root.Kind() != reflect.Struct {
		return out, nil
	}
	err := walkFields(root, nil, func(field reflect.StructField, path []int) (bool, error) {
		if !field.IsExported() {
			return false, nil
		}
		indexSpec, indexed := field.Tag.Lookup(indexTag)
		cacheSpec, cached := field.Tag.Lookup(cacheTag)
		searchSpec, searched := field.Tag.Lookup(searchTag)
		if searched {
			text, err := tagText[T](field, path, searchSpec)
			if err != nil {
				return true, err
			}
			out.text = append(out.text, text)
		}
		if indexed {
			index, err := tagIndex[T](field, path, indexSpec)
			if err != nil {
				return true, err
			}
			if index.Sort != nil {
				out.sortPath = path
			}
			out.indexes = append(out.indexes, index)
		}
		if cached {
			anchor, ref, err := tagCache[T](field, path, cacheSpec)
			if err != nil {
				return true, err
			}
			if anchor != nil {
				out.anchors = append(out.anchors, anchor)
			}
			if ref != nil {
				out.refs = append(out.refs, ref)
			}
		}
		return indexed || cached || searched, nil
	})
	return out, err
}

// walkFields visits every exported field. An embedded struct is offered to
// visit first and descended into only when visit does not claim it.
func walkFields(t reflect.Type, prefix []int, visit func(reflect.StructField, []int) (bool, error)) error {
	for i := range t.NumField() {
		field := t.Field(i)
		path := append(slices.Clone(prefix), i)
		if !field.IsExported() && !field.Anonymous {
			continue
		}
		claimed, err := visit(field, path)
		if err != nil {
			return err
		}
		if !claimed && field.Anonymous && field.Type.Kind() == reflect.Struct {
			if err := walkFields(field.Type, path, visit); err != nil {
				return err
			}
		}
	}
	return nil
}

func tagIndex[T any](field reflect.StructField, path []int, tag string) (Index[T], error) {
	name, options, _ := strings.Cut(tag, ",")
	if name == "" || name == "-" {
		name = jsonName(field)
	}
	multi, sort := false, false
	for option := range strings.SplitSeq(options, ",") {
		switch option {
		case "":
		case "multi":
			multi = true
		case "sort":
			sort = true
		default:
			return Index[T]{}, fmt.Errorf("collection: field %s has unknown index option %q", field.Name, option)
		}
	}
	read := func(value T) reflect.Value { return fieldAt(reflect.ValueOf(value), path) }
	if sort {
		if multi || !sortable(field.Type) {
			return Index[T]{}, fmt.Errorf("collection: sort index %q on field %s must be one time.Time or number", name, field.Name)
		}
		return Index[T]{Name: name, Sort: func(value T) float64 { return sortScore(read(value)) }}, nil
	}
	if multi && field.Type.Kind() != reflect.Slice {
		return Index[T]{}, fmt.Errorf("collection: multi index %q on field %s needs a slice", name, field.Name)
	}
	return Index[T]{Name: name, Values: func(value T) []string { return filedValues(read(value), multi) }}, nil
}

func tagText[T any](field reflect.StructField, path []int, tag string) (TextField[T], error) {
	if tag != "title" && tag != "text" {
		return TextField[T]{}, fmt.Errorf("collection: field %s has search tag %q, not title or text", field.Name, tag)
	}
	return TextField[T]{Name: jsonName(field), Title: tag == "title", Value: func(value T) string {
		text, _ := filedString(fieldAt(reflect.ValueOf(value), path))
		return text
	}}, nil
}

func jsonName(field reflect.StructField) string {
	if name, _, _ := strings.Cut(field.Tag.Get("json"), ","); name != "" && name != "-" {
		return name
	}
	return field.Name
}

// fieldAt follows path through v; a nil pointer on the way is the zero Value.
func fieldAt(v reflect.Value, path []int) reflect.Value {
	for _, i := range path {
		for v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return reflect.Value{}
			}
			v = v.Elem()
		}
		v = v.Field(i)
	}
	return v
}

func sortable(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return true
	}
	return t == timeType
}

func sortScore(v reflect.Value) float64 {
	for v.IsValid() && v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return 0
		}
		v = v.Elem()
	}
	switch {
	case !v.IsValid():
		return 0
	case v.Type() == timeType:
		return float64(v.Interface().(time.Time).UnixMilli())
	case v.CanInt():
		return float64(v.Int())
	case v.CanUint():
		return float64(v.Uint())
	default:
		return v.Float()
	}
}

func filedValues(v reflect.Value, multi bool) []string {
	if !multi {
		if s, ok := filedString(v); ok {
			return []string{s}
		}
		return nil
	}
	if !v.IsValid() {
		return nil
	}
	out := make([]string, 0, v.Len())
	for i := range v.Len() {
		if s, ok := filedString(v.Index(i)); ok {
			out = append(out, s)
		}
	}
	return out
}

// filedString is the string a field value is filed under; an empty or nil
// value is filed under nothing.
func filedString(v reflect.Value) (string, bool) {
	for v.IsValid() && v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return "", false
		}
		v = v.Elem()
	}
	if !v.IsValid() {
		return "", false
	}
	var s string
	switch {
	case v.Type().Implements(marshalerType):
		raw, err := v.Interface().(encoding.TextMarshaler).MarshalText()
		if err != nil {
			panic(fmt.Sprintf("collection: index value %s cannot be filed: %v", v.Type(), err))
		}
		s = string(raw)
	case v.Type().Implements(stringerType):
		s = v.Interface().(fmt.Stringer).String()
	case v.Kind() == reflect.String:
		s = v.String()
	case v.Kind() == reflect.Bool:
		s = strconv.FormatBool(v.Bool())
	case v.CanInt():
		s = strconv.FormatInt(v.Int(), 10)
	case v.CanUint():
		s = strconv.FormatUint(v.Uint(), 10)
	default:
		s = fmt.Sprint(v.Interface())
	}
	return s, s != ""
}
