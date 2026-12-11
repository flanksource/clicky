---
title: Struct tags
description: Tags read from ListOpts, action flags, row types, schema-driven forms and cache collection records.
---

clicky reads struct tags in four places:

- option structs, which become flags and query parameters
- row types, which are rendered and sorted
- types published as a JSON Schema, which become forms
- the record types of a [cache collection](/cache/collection/), which declare indexes and lifetimes

A malformed `split`, `file`, `default`, `index` or `cache` tag is an error when clicky first reads the struct (command registration, or `collection.New`), not a silently ignored value.

## Option structs (`ListOpts`, action flags, command options)

| Tag | Example | Meaning |
| --- | --- | --- |
| `flag` | `flag:"team"` · `flag:"limit,l"` | flag / query parameter name, optional shorthand |
| `short` | `short:"t"` | shorthand (wins over the comma form) |
| `help` | `help:"Owning team"` | help text and OpenAPI description |
| `category` | `category:"Formatting"` | groups the flag under that heading in help |
| `default` | `default:"now-7d"` | default value |
| `required` | `required:"true"` | required flag |
| `hidden` | `hidden:"true"` | hidden from help |
| `enum` | `enum:"asc,desc"` | allowed values |
| `split` | `split:"false"` | repeatable literal `[]string` values; preserves quotes and commas instead of parsing CSV |
| `args` | `args:"true"` | bind positional arguments |
| `stdin` | `stdin:"true"` | receives piped stdin (one field per struct) |
| `clicky` | `clicky:"cli-file-read"` · `clicky:"rpc-file-read"` | opt into `@file` / `@url` expansion: `cli-file-read` reads from the operator's machine, `rpc-file-read` from the server's |
| `file` | `file:"true"` | the value names local files that a remote client uploads (`x-clicky-file`). Allowed on a `string` flag, which names one file, or on a `string` / `[]string` `args` field, which names one or more |
| `index` | `index:"labels"` | on a `clicky.MultiFilter` bound by [`collection.List`](/cache/collection-lifetimes/#serve-a-collection-as-an-entity): the collection index the filter reads. Defaults to the `flag` name |

Supported field types: `string`, `int`, `bool`, `[]string`, `[]int`, `clicky.MultiFilter`, `time.Time` (with date-math) and `duration.Duration`. Embedded structs are walked. Named struct fields are not.

Marker methods on option structs:

| Method | Interface | Used by |
| --- | --- | --- |
| `ClickyActionFlags()` | `clicky.ActionFlags` | `GetWithFlags`, `DeleteWithFlagsAndContext`, actions, bulk `WithFlags`, primary action |
| `Filters() []clicky.Filter[T]` | `clicky.Filterable[T]` | typed actions, `AddNamedCommand` |
| `SetClickyActionID(id)` | `entity.ActionIDSetter` | typed actions |
| `SetClickyActionContext(ctx, id)` | `entity.ActionContextSetter` | typed actions |
| `SetSort(SortOptions)` | `clicky.SortCarrier` (embed `clicky.SortOptions`) | sortable lists |
| `GetName() string` | `clicky.Name` | custom command name |
| `Help() api.Textable` | `clicky.Help` | custom command long help |

## Row types (`T`, `R`)

| Tag | Example | Meaning |
| --- | --- | --- |
| `json` | `json:"name"` | wire name |
| `pretty` | `pretty:"label=Updated,format=date"` | rendering: label, color, format, `short`, `-` to hide |
| `sort` | `sort:"updated"` | public sort key for [server-side sorting](/entities/sorting-and-paging/) |

Row types must implement `clicky.EntityItem` (`GetID()`, `GetName()`). They can also implement `api.TableProvider`, `PrettyRow` or `PrettyShort` to control table and cell rendering.

## Schema fields (`clicky:` form tags)

When clicky publishes a Go type as a JSON Schema, such as a response type or a form's object, a `clicky:"…"` tag on a field shapes its property. Tokens are comma-separated:

| Token | Example | Schema effect |
| --- | --- | --- |
| `type=` | `clicky:"type=k8s-secret-selector"` | widget: [`x-clicky-component`](/reference/x-clicky/#x-clicky-component) |
| `title=` | `clicky:"title=Endpoint"` | `title` |
| `desc=` | `clicky:"desc=Base URL of the API"` | `description` |
| `format=` | `clicky:"format=password"` | `format` |
| `source=` | `clicky:"source=secret"` | `x-clicky-default-source` (`value` or `secret`) |
| `property=` | `clicky:"property=auth"` | `x-clicky-property`, a consumer-defined nesting key |
| `order=` | `clicky:"order=2"` | `x-clicky-order`, the property's render order |
| `required` | `clicky:"required"` | adds the field to `required` |

A field with a `clicky` tag is a form field, so it is required only when the tag says `required`. A field without one is required unless its `json` tag has `omitempty` or it is a pointer, map, slice or interface. `json:"-"` and `pretty:"hide"` leave the field out of the schema. See [x-clicky extensions](/reference/x-clicky/) for how front ends read these.

## Cache collection records

The record type of a [`collection.Collection`](/cache/collection/) declares its indexes with `index:` and its lifetimes with `cache:`. `New` reads them once and fails on a bad tag.

| Tag | Example | Meaning |
| --- | --- | --- |
| `index` | `index:"-"` · `index:"team"` | equality index. `-` or an empty name uses the field's JSON name |
| `index` `multi` | `index:"-,multi"` | equality index over a slice: the record is filed under each element |
| `index` `sort` | `index:"-,sort"` | the collection's order and L2 membership score. One per collection, on a `time.Time` or number field |
| `cache` `ref` | `cache:"ref"` | the field that [ranks records by `last_ref`](/cache/collection-prewarm/#ranking-by-last_ref) |
| `cache` `ttl-l1` / `ttl-l2` | `cache:"ttl-l1=24h,ttl-l2=720h"` | the [expiry anchor](/cache/collection-lifetimes/#record-lifetimes): records live in L1 until the field's time plus `ttl-l1`, and in L2 until it plus `ttl-l2`. Both must be positive, and `ttl-l1` may not exceed `ttl-l2` |

`cache:` fields must be `time.Time`. One field may carry both `ref` and the TTLs (`cache:"ref,ttl-l1=24h,ttl-l2=720h"`). Embedded structs are walked.

```go
type Run struct {
	ID        string    `json:"id"`
	Status    string    `json:"status" index:"-"`
	Labels    []string  `json:"labels" index:"-,multi"`
	StartedAt time.Time `json:"startedAt" index:"-,sort" cache:"ttl-l1=24h,ttl-l2=720h"`
}
```
