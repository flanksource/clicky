// @live
// Collection read paths: Get falls through L1, L2 and the Source; Query
// selects ids from a scope's postings, orders and pages them, then reads only
// the page's values. Render with: make docs-site-diagrams
import type { ReactNode } from 'react';
import { Arrow, Diagram } from '@flanksource/facet';
import { Card, Chip, Chips, canvas, Line, NIGHT, Title } from './night';
import { Band, CACHE, Code, EdgeLabel, flow } from './cache-kit';

function Stage({ id, n, title, color, children }: { id: string; n: number; title: string; color: string; children: ReactNode }) {
  return (
    <Card id={id} label={`step ${n}`} color={color} width={218}>
      <Title size={16}>{title}</Title>
      <Line size={13}>{children}</Line>
    </Card>
  );
}

export default function CollectionRead() {
  return (
    <div style={canvas(1320, '48px 48px')}>
      <Diagram className="relative">
        {(id) => (
          <>
            <Band label="Get(ctx, key)" color={CACHE.l1}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'stretch' }}>
                <Card id={id('l1')} label="L1" color={CACHE.l1} width={330}>
                  <Title size={17}>memory.Cache</Title>
                  <Line>Returns the held value unless it is missing or marked stale.</Line>
                  <Chips>
                    <Chip color={CACHE.l1}>~0.1–0.4 µs</Chip>
                  </Chips>
                </Card>
                <Card id={id('l2')} label="L2" color={CACHE.l2} width={330}>
                  <Title size={17}>GET {'{ns}'}:r:scope:id</Title>
                  <Line>One round trip, then decode the revision header and zstd JSON. The record goes into L1 and the scope index.</Line>
                  <Chips>
                    <Chip color={CACHE.l2}>~3 µs in process</Chip>
                    <Chip color={CACHE.l2}>~47 µs loopback Redis</Chip>
                  </Chips>
                </Card>
                <Card id={id('source')} label="Options.Source" color={CACHE.source} width={330}>
                  <Title size={17}>your system of record</Title>
                  <Line>Concurrent misses of one record share one read, which is then Put. With RefreshAfter, older reads return at once and refresh in the background.</Line>
                </Card>
              </div>
            </Band>

            <Band label="Query(ctx, q) · Counts(ctx, q, index)" color={CACHE.surface} style={{ marginTop: 56 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'stretch' }}>
                <Stage id={id('scopes')} n={1} title="Scopes" color={CACHE.surface}>
                  <Code>q.Scopes</Code>, else every scope in <Code>{'{ns}'}:scopes</Code>
                </Stage>
                <Stage id={id('ensure')} n={2} title="Load the index" color={CACHE.surface}>
                  Once per scope per process: a snapshot plus the changes after it, or every record via ZRANGE and MGET
                </Stage>
                <Stage id={id('select')} n={3} title="Select ids" color={CACHE.surface}>
                  Each filter's patterns against its postings, intersected across filters, then Since and Until
                </Stage>
                <Stage id={id('sort')} n={4} title="Sort and page" color={CACHE.surface}>
                  By sort score, then scope and id. Offset, Limit, Total and HasMore come from the ids alone
                </Stage>
                <Stage id={id('read')} n={5} title="Read the page" color={CACHE.surface}>
                  Values from L1, the rest in one MGET. A Match predicate reads every candidate instead
                </Stage>
              </div>
            </Band>

            <Arrow from={id('l1')} to={id('l2')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.l2)} labels={{ middle: <EdgeLabel>miss or stale</EdgeLabel> }} />
            <Arrow from={id('l2')} to={id('source')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.source)} labels={{ middle: <EdgeLabel>not in L2</EdgeLabel> }} />
            <Arrow from={id('scopes')} to={id('ensure')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.surface)} />
            <Arrow from={id('ensure')} to={id('select')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.surface)} />
            <Arrow from={id('select')} to={id('sort')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.surface)} />
            <Arrow from={id('sort')} to={id('read')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.surface)} />
          </>
        )}
      </Diagram>
      <div style={{ marginTop: 20, fontSize: 13, color: NIGHT.muted }}>Counts runs steps 1–3 without the filter on the counted index and tallies the postings; it reads no values.</div>
    </div>
  );
}
