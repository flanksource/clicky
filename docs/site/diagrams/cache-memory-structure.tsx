// @live
// memory.Cache internals: values live in a concurrent map; a B-tree of live keys serves
// ordered ranges; with a byte limit or an explicit eviction policy, two more
// B-trees order entries by size and by deadline for eviction.
// Render with: make docs-site-diagrams
import { Arrow, Diagram } from '@flanksource/facet';
import { Card, Chip, Chips, canvas, Line, NIGHT, Title } from './night';
import { CACHE, EdgeLabel, Field, Fields, flow, Note } from './cache-kit';

export default function MemoryStructure() {
  return (
    <div style={canvas(1320, '48px 48px')}>
      <Diagram className="relative">
        {(id) => (
          <>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <Card id={id('api')} label="memory.Cache[V]" color={CACHE.surface} width={300}>
                <Title size={17}>One typed cache</Title>
                <Line>Values are stored and returned by Go assignment; EncodedCache stores JSON bytes and decodes a copy per read.</Line>
                <Chips>
                  <Chip>Set</Chip>
                  <Chip>Get</Chip>
                  <Chip>MGet</Chip>
                  <Chip>Del</Chip>
                  <Chip>Expire</Chip>
                  <Chip>Range</Chip>
                  <Chip>Rows</Chip>
                  <Chip>GetOrLoad</Chip>
                  <Chip>Stats</Chip>
                </Chips>
              </Card>

              <Card id={id('values')} label="values · concurrent map" color={CACHE.l1} width={370}>
                <Title size={17}>key → *record[V]</Title>
                <Fields>
                  <Field name="value" type="V" />
                  <Field name="ttl" type="time.Duration" note="per write, else the expiry policy" />
                  <Field name="id" type="uint64" note="generation, matched by the indexes" />
                  <Field name="bytes" type="uint64" note="measured on Set" />
                </Fields>
                <Note style={{ marginTop: 12 }}>
                  With only MaxEntries, a frequency and recency admission policy evicts.
                </Note>
              </Card>

              <div style={{ display: 'flex', flexDirection: 'column', gap: 36 }}>
                <Card id={id('keys')} label="key index · B-tree" color={CACHE.l2} width={340}>
                  <Title size={17}>key → id, bytewise order</Title>
                  <Line>Range copies it on write, then walks Prefix ∩ [Start, End) and reads each value without touching the admission policy.</Line>
                  <Chips>
                    <Chip color={CACHE.l2}>tenant-2:repo-00002</Chip>
                    <Chip color={CACHE.l2}>tenant-2:repo-00006</Chip>
                  </Chips>
                </Card>
                <Card id={id('capacity')} label="capacity · MaxBytes" color={NIGHT.purple} width={340}>
                  <Title size={17}>two eviction orders</Title>
                  <Fields>
                    <Field name="bySize" type="B-tree" note="EvictLargest (default) or EvictSmallest" />
                    <Field name="byExpiry" type="B-tree" note="earliest deadline first" />
                  </Fields>
                  <Note style={{ marginTop: 12 }}>Over a limit, an expired entry goes first, then the next in size order. A value larger than MaxBytes is rejected.</Note>
                </Card>
              </div>
            </div>

            <Arrow from={id('api')} to={id('values')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.l1)} labels={{ middle: <EdgeLabel>Get, Set</EdgeLabel> }} />
            <Arrow from={id('values')} to={id('keys')} startAnchor={{ position: 'right', offset: { y: -60 } }} endAnchor="left" {...flow(CACHE.l2)} labels={{ middle: <EdgeLabel>on admit</EdgeLabel> }} />
            <Arrow from={id('values')} to={id('capacity')} startAnchor={{ position: 'right', offset: { y: 60 } }} endAnchor="left" {...flow(NIGHT.purple)} labels={{ middle: <EdgeLabel>on write</EdgeLabel> }} />
          </>
        )}
      </Diagram>
    </div>
  );
}
