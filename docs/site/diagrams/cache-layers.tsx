// @live
// Cache layers: the tiers a collection reads through, from the prewarmed L0
// down to the system it caches, with what each tier holds, what bounds it and
// how a Get, a Query and a Put travel through them. For the cache guide's
// overview page.
// Render with: make docs-site-diagrams
import { Arrow, Diagram } from '@flanksource/facet';
import { Card, Chip, Chips, canvas, Line, NIGHT, Title } from './night';
import { CACHE, Code, EdgeLabel, flow, link, Note, StepLine } from './cache-kit';

const L0 = NIGHT.rail;
const TIER = 660;
const PATH = 410;

function Bound({ children }: { children: string }) {
  return <Chip color={NIGHT.text}>{children}</Chip>;
}

export default function CacheLayers() {
  return (
    <div style={canvas(1200, '48px 48px')}>
      <Diagram className="relative">
        {(id) => (
          <div style={{ display: 'flex', justifyContent: 'space-between', gap: 34 }}>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 64 }}>
              <Card id={id('l0')} label="L0 · prewarm" color={L0} width={TIER}>
                <Title size={17}>The highest-ranked records of each scope, held in process</Title>
                <Line>
                  Ranked by <Code>last_ref</Code> = max(the <Code>cache:"ref"</Code> field, last access). Kept outside Otter, so eviction never drops a prewarmed record. A query is answered here when the scope's recorded seed proof covers every record the page could hold.
                </Line>
                <Chips>
                  <Bound>MinCount..Count</Bound>
                  <Bound>MinSince..Since</Bound>
                  <Bound>Bytes</Bound>
                  <Chip>adaptive size</Chip>
                  <Chip>Touch</Chip>
                </Chips>
              </Card>

              <Card id={id('l1')} label="L1 · memory" color={CACHE.l1} width={TIER}>
                <Title size={17}>Every record this process has read or written</Title>
                <Line>
                  An Otter <Code>memory.Cache</Code> with W-TinyLFU eviction and a per-record lifetime, plus the index entries queries filter and sort on. Followers keep it current from the changelog.
                </Line>
                <Chips>
                  <Bound>ttl-l1</Bound>
                  <Bound>Options.Memory</Bound>
                  <Chip>indexes</Chip>
                  <Chip>Listen</Chip>
                </Chips>
              </Card>

              <Card id={id('l2')} label="L2 · shared store" color={CACHE.l2} width={TIER}>
                <Title size={17}>The records every process shares</Title>
                <Line>
                  A <Code>cache.ChangeStore</Code>: Redis or Valkey, or <Code>cache.NewMemory()</Code> in one process. It holds the record payloads, the ref sorted set, the seed watermark, index snapshots and the changelog. Writes commit as guarded batches with their changelog events.
                </Line>
                <Chips>
                  <Bound>ttl-l2</Bound>
                  <Chip>Apply</Chip>
                  <Chip>changelog</Chip>
                  <Chip>watermark</Chip>
                  <Chip>snapshot</Chip>
                </Chips>
              </Card>

              <Card id={id('src')} label="Source" color={CACHE.source} width={TIER}>
                <Title size={17}>The system the collection caches</Title>
                <Line>Usually a database. The collection calls it only through the functions you give it, and measures each one to pick the cheapest.</Line>
                <Chips>
                  <Chip color={CACHE.source}>Source</Chip>
                  <Chip color={CACHE.source}>SourceMany</Chip>
                  <Chip color={CACHE.source}>SourceChanged</Chip>
                  <Chip color={CACHE.source}>QuerySource</Chip>
                </Chips>
              </Card>
            </div>

            <div style={{ display: 'flex', flexDirection: 'column', gap: 40, paddingTop: 8 }}>
              <Card id={id('get')} label="Get" color={CACHE.surface} width={PATH}>
                <StepLine n={1} color={CACHE.surface}>L0, then L1, unless the record is stale; an L1 hit is promoted when it ranks into L0</StepLine>
                <StepLine n={2} color={CACHE.surface}>L2 on a miss, kept in L1</StepLine>
                <StepLine n={3} color={CACHE.surface}><Code>Source</Code> when L2 has none, stored through to L2</StepLine>
                <Note style={{ marginTop: 12 }}>Every Get is an access: it raises the record's last_ref.</Note>
              </Card>

              <Card id={id('query')} label="Query" color={CACHE.surface} width={PATH}>
                <StepLine n={1} color={CACHE.surface}>L0 when its seed proof covers the page</StepLine>
                <StepLine n={2} color={CACHE.surface}><Code>QuerySource</Code> otherwise, limit and offset pushed down; its rows are not stored</StepLine>
                <Note style={{ marginTop: 12 }}>Pages that reach below L0 grow it; quiet windows shrink it.</Note>
              </Card>

              <Card id={id('fill')} label="Put, warm, refresh" color={CACHE.surface} width={PATH}>
                <StepLine n={1} color={CACHE.surface}>Write to L2 with its changelog event, in batches of 80 when warming</StepLine>
                <StepLine n={2} color={CACHE.surface}>Update L1 and the indexes; admit to L0 if the record ranks inside the bounds</StepLine>
                <StepLine n={3} color={CACHE.surface}>Refresh due records from <Code>SourceMany</Code> or <Code>SourceChanged</Code>, whichever costs less</StepLine>
              </Card>
            </div>

            <Arrow from={id('l0')} to={id('l1')} startAnchor={{ position: 'bottom', offset: { x: -60 } }} endAnchor={{ position: 'top', offset: { x: -60 } }} path="straight" {...flow(CACHE.l1)} labels={{ middle: <EdgeLabel>miss</EdgeLabel> }} />
            <Arrow from={id('l1')} to={id('l2')} startAnchor={{ position: 'bottom', offset: { x: -60 } }} endAnchor={{ position: 'top', offset: { x: -60 } }} path="straight" {...flow(CACHE.l2)} labels={{ middle: <EdgeLabel>miss</EdgeLabel> }} />
            <Arrow from={id('l2')} to={id('src')} startAnchor={{ position: 'bottom', offset: { x: -60 } }} endAnchor={{ position: 'top', offset: { x: -60 } }} path="straight" {...flow(CACHE.source)} labels={{ middle: <EdgeLabel>miss · past L0 · due</EdgeLabel> }} />

            <Arrow from={id('src')} to={id('l2')} startAnchor={{ position: 'top', offset: { x: 200 } }} endAnchor={{ position: 'bottom', offset: { x: 200 } }} path="straight" {...link(NIGHT.muted)} labels={{ middle: <EdgeLabel>store · seed · refresh</EdgeLabel> }} />
            <Arrow from={id('l2')} to={id('l1')} startAnchor={{ position: 'top', offset: { x: 200 } }} endAnchor={{ position: 'bottom', offset: { x: 200 } }} path="straight" {...link(NIGHT.muted)} labels={{ middle: <EdgeLabel>read · changelog</EdgeLabel> }} />
            <Arrow from={id('l1')} to={id('l0')} startAnchor={{ position: 'top', offset: { x: 200 } }} endAnchor={{ position: 'bottom', offset: { x: 200 } }} path="straight" {...link(NIGHT.muted)} labels={{ middle: <EdgeLabel>admit by rank</EdgeLabel> }} />
          </div>
        )}
      </Diagram>
    </div>
  );
}
