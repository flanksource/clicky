// Copy and product evidence for the landing page. The Go registration and every
// terminal transcript below are taken from examples/enitity in this repository:
// the registration is an excerpt of internal/entitydemo/filters.go, and the
// outputs were captured by running that example (`go run ./enitity …` from
// examples/). Re-capture them when the example changes; do not hand-edit values.
// The explorer screenshot is `entity-demo serve-ui` at /stack, 1100x400 at 2x,
// light theme, sidebar collapsed, captured as the <main> element only.
import explorerStack from '../../assets/landing/explorer-stack.png';

// Docs pages the landing page links to, as Starlight entry ids. index.astro
// checks each one against the docs collection and fails the build on a typo.
export const DOC = {
  quickStart: 'getting-started',
  concepts: 'concepts',
  entities: 'entities/overview',
  crud: 'entities/crud',
  actions: 'entities/actions',
  filters: 'filters/overview',
  aiTools: 'runtime/ai-tools',
  pretty: 'pretty/overview',
  reference: 'reference/api-index',
} as const;

export type DocKey = keyof typeof DOC;

export const REPO_URL = 'https://github.com/flanksource/clicky';
export const EXAMPLE_URL = `${REPO_URL}/tree/main/examples/enitity`;
export const GO_GET = 'go get github.com/flanksource/clicky';

export const REGISTRATION_SOURCE = 'examples/enitity/internal/entitydemo/filters.go';

export const REGISTRATION = `clicky.NewEntity[stack, stackListOpts, stackDetail]("stack").
	Aliases("stacks", "svc").
	Filters(stackFilters...).
	List(store.listStacks).
	GetWithFlags(inspectFlags{}, store.getStack).
	Create(store.createStack).
	Update(store.updateStack).
	Delete(store.deleteStack).
	WithAction(
		clicky.ActionWithFlags("restart", restartFlags{}, store.restartStack).
			WithShort("Restart a stack and record synthetic audit metadata"),
	).
	WithBulkAction(
		clicky.BulkActionWithFilter("pause", store.pauseStacks, store.pauseStacksByFilter).
			WithShort("Pause stacks directly by id or indirectly through filter mode"),
	).
	// Admin(...) view and ValidArgs(...) completion omitted
	Register()`;

// A transcript line: a command the reader would type, program output, or a
// muted note that is ours rather than the program's.
export type TranscriptLine = { kind: 'cmd' | 'out' | 'note'; text: string };

const cmd = (text: string): TranscriptLine => ({ kind: 'cmd', text });
const note = (text: string): TranscriptLine => ({ kind: 'note', text });
const out = (block: string): TranscriptLine[] => block.split('\n').map((text) => ({ kind: 'out', text }));

// cast is a root-relative asciicast in public/ (make docs-site-casts records
// it). When set, the panel plays it; lines stay as the no-JavaScript fallback.
// screenshot is a capture of the running example, shown after the lines.
export type Surface = {
  id: string;
  tab: string;
  caption: string;
  lines: TranscriptLine[];
  cast?: string;
  screenshot?: { src: ImageMetadata; alt: string };
};

export const SURFACES: Surface[] = [
  {
    id: 'cli',
    tab: 'CLI',
    caption: 'Cobra subcommands and flags',
    lines: [
      cmd('entity-demo stack --help'),
      ...out(`Manage stack resources

Aliases:
  stack, stacks, svc

Available Commands:
  create      Create a stack
  delete      Delete a stack
  get         Get a stack by ID
  list        List stack resources
  pause       Pause stacks directly by id or indirectly through filter mode
  restart     Restart a stack and record synthetic audit metadata`),
      note('  …'),
      ...out(`  update      Update a stack

Flags:
      --status string      Status label or canonical backend status id
      --tags strings       Return only stacks containing all of these tags
      --team string        Team slug or canonical backend team id`),
      note('  …'),
    ],
  },
  {
    id: 'tui',
    tab: 'TUI',
    caption: 'An interactive form for any command with -i',
    cast: '/casts/stack-restart-i.cast',
    lines: [
      cmd('entity-demo stack restart -i'),
      ...out(`stack restart
Restart a stack and record synthetic audit metadata

  id      stk-001
› ▾ Advanced  2 options · 2 set
    drain   Yes
    reason  manual

  Submit

enter collapse • tab next • shift+tab back • esc esc quit • ctrl+s submit`),
      note('# ctrl+s runs the command with the answers'),
      ...out(`Action: restart
Ids: stk-001
Reason: manual
Drain: true`),
    ],
  },
  {
    id: 'http',
    tab: 'REST',
    caption: 'The same handler over HTTP',
    lines: [
      cmd('entity-demo openapi serve --enable-executor --port 8080'),
      cmd('curl -X POST localhost:8080/api/v1/stack/stk-001/restart \\'),
      { kind: 'cmd', text: "    -H 'Content-Type: application/json' \\" },
      { kind: 'cmd', text: `    -d '{"reason":"deploy","drain":false}'` },
      ...out(`{
  "action": "restart",
  "ids": [
    "stk-001"
  ],
  "reason": "deploy"
}`),
    ],
  },
  {
    id: 'openapi',
    tab: 'OpenAPI',
    caption: 'Routes and x-clicky metadata in openapi.json',
    lines: [
      cmd('entity-demo openapi generate --output openapi.json'),
      note('# stack paths in openapi.json'),
      ...out(`GET     /api/v1/stack
POST    /api/v1/stack
PUT     /api/v1/stack
GET     /api/v1/stack/{id}
DELETE  /api/v1/stack/{id}
POST    /api/v1/stack/{id}/pause
POST    /api/v1/stack/{id}/restart`),
      note('# GET /api/v1/stack, for the clicky-ui explorer'),
      ...out(`"x-clicky": {
  "command": "stack",
  "surface": "stack",
  "verb": "list",
  "scope": "collection",
  "supportsLookup": true
}`),
    ],
  },
  {
    id: 'mcp',
    tab: 'MCP',
    caption: 'Tools for AI assistants',
    lines: [
      cmd('entity-demo mcp tools'),
      ...out(`23 tool(s) available.

stack restart
  Restart a stack and record synthetic audit metadata
  id       string    required
  drain    boolean   optional   default: true
  reason   string    optional   default: manual`),
      note('# also: stack list, get, create, update, delete, pause'),
      cmd('entity-demo mcp serve'),
    ],
  },
  {
    id: 'ui',
    tab: 'UI',
    caption: 'The clicky-ui explorer, embedded and served',
    lines: [
      cmd('entity-demo serve-ui'),
      ...out(`🚀 Entity UI listening on http://localhost:8080`),
      note('# /stack: the filter bar, action buttons and table below'),
      note('# come from the same filters, actions and pretty tags'),
    ],
    screenshot: {
      src: explorerStack,
      alt: 'The clicky-ui explorer at /stack: Create, Seed, Summary and Pause action buttons, a filter bar with Filter, Include archived, Region and a date range, and a table of stacks with Id, Name, Team, Cluster, Status, Region, Tags, Version and Last deploy columns.',
    },
  },
  {
    id: 'chat',
    tab: 'AI Chat',
    caption: 'LLM tools for the built-in AI chat, with permissions',
    // Method and hints from GET /api/chat/tools; the permission column is what
    // captain resolves them to, pinned by entitydemo's chat_permissions test.
    lines: [
      cmd('curl -s localhost:8080/api/chat/tools'),
      note('# 33 tools, one per operation; the stack tools resolve to:'),
      ...out(`TOOL            METHOD  HINTS        PERMISSION
stack           GET     read-only    allow
stack_get       GET     read-only    allow
stack_create    POST                 ask
stack_update    PUT     destructive  ask
stack_delete    DELETE  destructive  ask
stack_restart   POST                 ask
stack_pause     POST                 ask`),
      note('# allow runs at once; ask pauses the chat for approval'),
      note('# reads allow, writes ask, unless an action sets'),
      note('#   .WithToolPermission(entity.ToolPermissionOn)'),
    ],
  },
];

export const NAV: { label: string; doc: DocKey }[] = [
  { label: 'Getting started', doc: 'quickStart' },
  { label: 'Entities', doc: 'entities' },
  { label: 'Pretty printing', doc: 'pretty' },
  { label: 'MCP tools', doc: 'aiTools' },
  { label: 'Reference', doc: 'reference' },
];

export type FeatureIcon = 'stack' | 'table' | 'action' | 'filter' | 'ai' | 'format';

export const FEATURES: { title: string; body: string; doc: DocKey; icon: FeatureIcon; wide?: boolean }[] = [
  {
    title: 'One registry, many surfaces',
    body: 'CLI, HTTP executor, OpenAPI, the clicky-ui explorer and MCP all project from one registry. Over HTTP, clicky parses query and body parameters into the same flag map the CLI builds.',
    doc: 'concepts',
    icon: 'stack',
    wide: true,
  },
  {
    title: 'Typed entity CRUD',
    body: 'List, get, create, update and delete become subcommands and GET, POST, PUT and DELETE routes.',
    doc: 'crud',
    icon: 'table',
  },
  {
    title: 'Actions and bulk actions',
    body: 'Row verbs like `restart <id>` become commands, POST routes and selection-toolbar buttons.',
    doc: 'actions',
    icon: 'action',
  },
  {
    title: 'Filters and lookups',
    body: 'Typed flags, shell completion and a lookup endpoint that drives the UI filter bar. Filters turn raw flag values into what your backend expects.',
    doc: 'filters',
    icon: 'filter',
    wide: true,
  },
  {
    title: 'MCP tools for AI',
    body: '`mcp serve` exposes operations as tools with groups, approval defaults and destructive hints, so an assistant calls the handlers your CLI already runs.',
    doc: 'aiTools',
    icon: 'ai',
    wide: true,
  },
  {
    title: 'Pretty output, any format',
    body: '`pretty` tags render structs as tables, trees, JSON, YAML, CSV, Markdown, HTML, PDF or Excel.',
    doc: 'pretty',
    icon: 'format',
  },
];

// Moved from the former Starlight index page.
export const GENERATED: { from: string; get: string }[] = [
  { from: '`List` + `ListOpts` flags', get: '`app widgets [--flags]`, `GET /api/v1/widgets`, a filterable table in clicky-ui' },
  { from: '`Get`', get: '`app widgets get <id>`, `GET /api/v1/widgets/{id}`' },
  {
    from: '`Create` / `Update` / `Delete`',
    get: '`create key=value…`, `update <id> key=value…`, `delete <id>` plus the matching `POST`/`PUT`/`DELETE` routes',
  },
  { from: '`Filters`', get: 'typed flags, shell completion, a `?__lookup=filters` endpoint that drives the UI filter bar' },
  { from: '`WithAction` / `WithBulkAction`', get: '`app widgets restart <id>`, `POST /api/v1/widgets/{id}/restart`, selection-toolbar buttons' },
  { from: 'Tool hints', get: 'MCP tool annotations, approval defaults and grouping for AI clients' },
];

// The CLI layer for these products, per gtm/products/clicky/README.md (Proof).
export const BUILT_ON_CLICKY = ['Mission Control CLI', 'gavel', 'captain', 'UIR', 'Merivo'];
