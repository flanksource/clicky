// @live
// Collection DropScope: detach the scope's own keys, delete its records in
// guarded batches of 85 with a dropped event each, then a last scope event;
// other processes follow the events. Render with: make docs-site-diagrams
import { Arrow, Diagram } from '@flanksource/facet';
import { Card, canvas, NIGHT, Title } from './night';
import { CACHE, Code, EdgeLabel, flow, Mono, Note, StepLine } from './cache-kit';

export default function CollectionDrop() {
  return (
    <div style={canvas(1320, '48px 48px')}>
      <Diagram className="relative">
        {(id) => (
          <>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <Card id={id('drop')} label="DropScope(ctx, scope)" color={CACHE.surface} width={360}>
                <Title size={17}>Delete a scope and its records</Title>
                <StepLine n={1} color={CACHE.surface}>
                  Flush any write-back queue, then list the scope's ids
                </StepLine>
                <StepLine n={2} color={CACHE.surface}>
                  Delete the scope's own keys and unregister it, so no reader lists it
                </StepLine>
                <StepLine n={3} color={CACHE.surface}>
                  Delete the records in guarded batches of 85, each with a <Code>dropped</Code> event naming its ids
                </StepLine>
                <StepLine n={4} color={CACHE.surface}>
                  Append a last <Code>dropped</Code> event naming the scope, then forget it locally
                </StepLine>
                <Note style={{ marginTop: 14 }}>It reads no source. A batch whose records a writer moved meanwhile is read again and retried.</Note>
              </Card>

              <div style={{ display: 'flex', flexDirection: 'column', gap: 30 }}>
                <Card id={id('keys')} label="L2 · step 2" color={CACHE.l2} width={330}>
                  <Title size={17}>Scope keys</Title>
                  <div style={{ marginTop: 10 }}>
                    <Mono size={12} color={CACHE.l2}>{'DEL membership, ref sets'}</Mono>
                    <Mono size={12} color={CACHE.l2}>{'DEL snapshot, cursor, writer'}</Mono>
                    <Mono size={12} color={CACHE.l2}>{'DEL refresh lease, watermark'}</Mono>
                    <Mono size={12} color={CACHE.l2}>{'ZREM {ns}:scopes scope'}</Mono>
                  </div>
                </Card>
                <Card id={id('batch')} label="L2 · step 3, per 85 ids" color={CACHE.l2} width={330}>
                  <Title size={17}>Guarded batch</Title>
                  <div style={{ marginTop: 10 }}>
                    <Mono size={12} color={NIGHT.muted}>{'MGET revisions'}</Mono>
                    <Mono size={12} color={CACHE.l2}>{'guard  each :v == read'}</Mono>
                    <Mono size={12} color={CACHE.l2}>{'SET    :v = next  (tombstone)'}</Mono>
                    <Mono size={12} color={CACHE.l2}>{'DEL    :r payload'}</Mono>
                    <Mono size={12} color={CACHE.l2}>{'XADD   dropped ids'}</Mono>
                  </div>
                </Card>
              </div>

              <Card id={id('others')} label="other processes · followers" color={CACHE.l1} width={360}>
                <Title size={17}>Follow the events</Title>
                <StepLine n={5} color={CACHE.l1}>
                  On a batch event, re-read the ids they hold and tell their listeners those records were removed
                </StepLine>
                <StepLine n={6} color={CACHE.l1}>
                  On the scope event, unload the scope: L0, index, L1 records, pending accesses, refresh schedule
                </StepLine>
                <Note style={{ marginTop: 14 }}>
                  Not atomic against other writers: a record written after its batch survives. A snapshot from before the drop is never replayed over it.
                </Note>
              </Card>
            </div>

            <Arrow from={id('drop')} to={id('keys')} startAnchor={{ position: 'right', offset: { y: -60 } }} endAnchor="left" {...flow(CACHE.l2)} labels={{ middle: <EdgeLabel>2</EdgeLabel> }} />
            <Arrow from={id('drop')} to={id('batch')} startAnchor={{ position: 'right', offset: { y: 60 } }} endAnchor="left" {...flow(CACHE.l2)} labels={{ middle: <EdgeLabel>3 · Apply</EdgeLabel> }} />
            <Arrow from={id('batch')} to={id('others')} startAnchor="right" endAnchor="left" {...flow(CACHE.l1)} labels={{ middle: <EdgeLabel>5 · event</EdgeLabel> }} />
          </>
        )}
      </Diagram>
    </div>
  );
}
