// @live
// Collection prewarm: accesses raise each record's last_ref in a shared
// ranked set; a scope warms its highest-ranked records into L0 from L2 and
// the source; L0 then answers reads and the queries it covers, and a leased
// scheduler refreshes it. Render with: make docs-site-diagrams
import type { ReactNode } from 'react';
import { Arrow, Diagram } from '@flanksource/facet';
import { Card, Chip, Chips, canvas, Line, NIGHT, Title } from './night';
import { Band, CACHE, Code, EdgeLabel, Field, Fields, flow, Mono } from './cache-kit';

function Stage({ id, n, title, color, children }: { id: string; n: number; title: string; color: string; children: ReactNode }) {
  return (
    <Card id={id} label={`step ${n}`} color={color} width={218}>
      <Title size={16}>{title}</Title>
      <Line size={13}>{children}</Line>
    </Card>
  );
}

const ROW = { display: 'flex', justifyContent: 'space-between', alignItems: 'stretch' } as const;

export default function CollectionPrewarm() {
  return (
    <div style={canvas(1320, '48px 48px')}>
      <Diagram className="relative">
        {(id) => (
          <>
            <Band label="Rank · last_ref = max(ref field, last access)" color={CACHE.surface}>
              <div style={ROW}>
                <Card id={id('access')} label="this process" color={CACHE.surface} width={250}>
                  <Title size={16}>Get, Touch, Put</Title>
                  <Line size={13}>An access, or a Put's ref field, raises the record's rank here at once.</Line>
                </Card>
                <Card id={id('coalesce')} label="coalesced" color={CACHE.surface} width={250}>
                  <Title size={16}>pending accesses</Title>
                  <Line size={13}>Latest time per id and scope, flushed every second, on Flush and on Close.</Line>
                </Card>
                <Card id={id('refset')} label="L2 · sorted set" color={CACHE.l2} width={290}>
                  <Mono color={CACHE.l2}>{'{ns}:ref:<scope>'}</Mono>
                  <Line size={13}>ZADD GT, so ranks only rise; trimmed to 4×Count and to Since. A touched event goes to the changelog.</Line>
                </Card>
                <Card id={id('peers')} label="other processes" color={CACHE.l1} width={250}>
                  <Title size={16}>followers re-rank</Title>
                  <Line size={13}>ZMSCORE the touched ids, lift their ranks, and pull newly admitted ones into L0.</Line>
                </Card>
              </div>
            </Band>

            <Band label="Warm a scope · first read, or Prewarm(ctx, scopes…)" color={CACHE.l1} style={{ marginTop: 56 }}>
              <div style={ROW}>
                <Stage id={id('w1')} n={1} title="Rank" color={CACHE.l1}>
                  The scope's ids by last_ref, newest first: inside Since, or the top 4×Count
                </Stage>
                <Stage id={id('w2')} n={2} title="Plan" color={CACHE.l1}>
                  Cut the list at Count, and at Bytes by the mean record size
                </Stage>
                <Stage id={id('w3')} n={3} title="Read L2" color={CACHE.l2}>
                  MGET the planned records Batch at a time; stop early once Count or Bytes is met
                </Stage>
                <Stage id={id('w4')} n={4} title="Load misses" color={CACHE.source}>
                  SourceMany batches or one SourceChanged scan, whichever the measured costs say is cheaper
                </Stage>
                <Stage id={id('w5')} n={5} title="Serve, then finish" color={CACHE.l1}>
                  Steps that fit Within run before the first read returns; the rest at Concurrency, within Budget
                </Stage>
              </div>
            </Band>

            <Band label="Serve and refresh" color={NIGHT.purple} style={{ marginTop: 56 }}>
              <div style={ROW}>
                <Card id={id('query')} label="Query · Counts" color={CACHE.surface} width={360}>
                  <Title size={16}>answered by L0 when it covers</Title>
                  <Line size={13}>L0 holds every record ranked above its floor. A newest-first page on the ref field that ends above it, or a Since above it, is exact.</Line>
                  <Chips>
                    <Chip color={CACHE.source}>else QuerySource</Chip>
                    <Chip>else Partial: true</Chip>
                  </Chips>
                </Card>
                <Card id={id('l0')} label="L0 · per scope" color={CACHE.l1} width={360}>
                  <Title size={16}>the highest-ranked records</Title>
                  <Fields>
                    <Field name="entries" type="map[id]*entry" note="shared with L1" />
                    <Field name="order" type="B-tree (last_ref, id)" note="lowest evicted first" />
                    <Field name="due" type="heap of refresh times" />
                  </Fields>
                  <Line size={13}>Outside L1's eviction. The scope's index holds only L0, plus records in an anchor's L1 window.</Line>
                </Card>
                <Card id={id('refresh')} label="refresh scheduler" color={CACHE.source} width={360}>
                  <Title size={16}>due records, one process per scope</Title>
                  <Line size={13}>
                    The holder of <Code>{'{ns}:refresh:<scope>:lease'}</Code> re-reads due records: selectively with SourceMany, or with one SourceChanged scan since the watermark, by n × perID against perScan.
                  </Line>
                </Card>
              </div>
            </Band>

            <Arrow from={id('access')} to={id('coalesce')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.surface)} />
            <Arrow from={id('coalesce')} to={id('refset')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.l2)} labels={{ middle: <EdgeLabel>1s</EdgeLabel> }} />
            <Arrow from={id('refset')} to={id('peers')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.l1)} />
            <Arrow from={id('w1')} to={id('w2')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.l1)} />
            <Arrow from={id('w2')} to={id('w3')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.l1)} />
            <Arrow from={id('w3')} to={id('w4')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.source)} />
            <Arrow from={id('w4')} to={id('w5')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.l1)} />
            <Arrow from={id('l0')} to={id('query')} startAnchor="left" endAnchor="right" path="straight" {...flow(CACHE.surface)} />
            <Arrow from={id('refresh')} to={id('l0')} startAnchor="left" endAnchor="right" path="straight" {...flow(CACHE.source)} />
          </>
        )}
      </Diagram>
    </div>
  );
}
