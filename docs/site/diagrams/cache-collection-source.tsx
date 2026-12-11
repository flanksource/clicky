// @live
// Collection read-through: Get falls through L0/L1, L2 and the Source, storing
// what the Source returns; a held value past RefreshAfter is served at once and
// refreshed from the Source in the background. Render with: make docs-site-diagrams
import { Arrow, Diagram } from '@flanksource/facet';
import { Card, canvas, Line, Title } from './night';
import { CACHE, Code, EdgeLabel, flow, Note, StepLine } from './cache-kit';

export default function CollectionSource() {
  return (
    <div style={canvas(1320, '48px 48px')}>
      <Diagram className="relative">
        {(id) => (
          <>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <Card id={id('get')} label="Get(ctx, key)" color={CACHE.surface} width={360}>
                <Title size={17}>Read through</Title>
                <StepLine n={1} color={CACHE.surface}>
                  Serve the record from L0 or L1 when this process holds it and it is not stale
                </StepLine>
                <StepLine n={2} color={CACHE.surface}>
                  Else read it from L2
                </StepLine>
                <StepLine n={3} color={CACHE.surface}>
                  On an L2 miss, read the Source. Concurrent misses of one record share one call
                </StepLine>
                <StepLine n={4} color={CACHE.surface}>
                  <Code>Put</Code> what the Source returns: L1, L2 and the changelog
                </StepLine>
                <Note style={{ marginTop: 14 }}>A Source returns collection.ErrNotFound for a record that no longer exists.</Note>
              </Card>

              <div style={{ display: 'flex', flexDirection: 'column', gap: 34 }}>
                <Card id={id('l1')} label="L0 · L1 · this process" color={CACHE.l1} width={280}>
                  <Title size={17}>Held records</Title>
                  <Line>Typed values, no decode</Line>
                </Card>
                <Card id={id('l2')} label="L2 · shared store" color={CACHE.l2} width={280}>
                  <Title size={17}>Payload and revision</Title>
                  <Line>Shared by every process</Line>
                </Card>
                <Card id={id('source')} label="Source · your system" color={CACHE.source} width={280}>
                  <Title size={17}>The truth</Title>
                  <Line>A database row, an API object</Line>
                </Card>
              </div>

              <Card id={id('refresh')} label="RefreshAfter · Refresh(keys)" color={CACHE.source} width={380}>
                <Title size={17}>Refresh from the Source</Title>
                <StepLine n={5} color={CACHE.source}>
                  A read past <Code>RefreshAfter</Code>, or of a record this process never sourced, returns the held value at once
                </StepLine>
                <StepLine n={6} color={CACHE.source}>
                  One background refresh per record re-reads the Source
                </StepLine>
                <StepLine n={7} color={CACHE.source}>
                  Compare by encoding: changed is stored, <Code>ErrNotFound</Code> is deleted, unchanged is left alone
                </StepLine>
                <StepLine n={8} color={CACHE.source}>
                  A failure goes to <Code>OnError</Code>; the next read tries again
                </StepLine>
                <Note style={{ marginTop: 14 }}>
                  <Code>Refresh(ctx, keys...)</Code> runs steps 6–7 on demand, such as on a PostgreSQL NOTIFY. A <Code>Freshness</Code> interval of zero marks a record immutable: never refreshed, only expired.
                </Note>
              </Card>
            </div>

            <Arrow from={id('get')} to={id('l1')} startAnchor={{ position: 'right', offset: { y: -90 } }} endAnchor="left" {...flow(CACHE.l1)} labels={{ middle: <EdgeLabel>1 · hit</EdgeLabel> }} />
            <Arrow from={id('get')} to={id('l2')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.l2)} labels={{ middle: <EdgeLabel>2 · GET</EdgeLabel> }} />
            <Arrow from={id('get')} to={id('source')} startAnchor={{ position: 'right', offset: { y: 90 } }} endAnchor="left" {...flow(CACHE.source)} labels={{ middle: <EdgeLabel>3 · once</EdgeLabel> }} />
            <Arrow from={id('refresh')} to={id('source')} startAnchor={{ position: 'left', offset: { y: 60 } }} endAnchor="right" {...flow(CACHE.source)} labels={{ middle: <EdgeLabel>6 · re-read</EdgeLabel> }} />
          </>
        )}
      </Diagram>
    </div>
  );
}
