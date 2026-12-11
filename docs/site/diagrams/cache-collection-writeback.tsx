// @live
// Collection write-back: a write commits to L1, the index and the listeners at
// once and to an in-process overlay; a background flusher replays the coalesced
// queue against L2, where the changelog and other processes see it.
// Render with: make docs-site-diagrams
import { Arrow, Diagram } from '@flanksource/facet';
import { Card, canvas, Line, NIGHT, Title } from './night';
import { CACHE, Code, EdgeLabel, Field, Fields, flow, Mono, Note, StepLine } from './cache-kit';

export default function CollectionWriteBack() {
  return (
    <div style={canvas(1320, '48px 48px')}>
      <Diagram className="relative">
        {(id) => (
          <>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <Card id={id('put')} label="Put(run) · this process" color={CACHE.surface} width={330}>
                <Title size={17}>Returns before L2 is written</Title>
                <StepLine n={1} color={CACHE.surface}>
                  Check the write's guards against the overlay, else L2
                </StepLine>
                <StepLine n={2} color={CACHE.surface}>
                  Queue the L2 operations in the overlay
                </StepLine>
                <StepLine n={3} color={CACHE.surface}>
                  Update L1, the scope index and the listeners, then return
                </StepLine>
                <Note style={{ marginTop: 14 }}>When the queue reaches QueueSize, the writer flushes before it returns. Nothing is dropped.</Note>
              </Card>

              <Card id={id('overlay')} label="overlay · in-process" color={CACHE.l1} width={360}>
                <Title size={17}>Pending writes</Title>
                <Fields>
                  <Field name="values" note="latest bytes per key, or a delete" />
                  <Field name="members" note="pending scope-set adds and removes" />
                  <Field name="queue" note="one op per record, in order" />
                </Fields>
                <Line>Every L2 read in this process checks the overlay first. A second write to a record replaces its queued op in place, so L2 only sees the latest state.</Line>
              </Card>

              <Card id={id('l2')} label="L2 · shared store" color={CACHE.l2} width={330}>
                <Title size={17}>Flushed, last writer wins</Title>
                <StepLine n={4} color={CACHE.l2}>
                  Every <Code>FlushInterval</Code> (100ms), or on <Code>Flush</Code> and <Code>Close</Code>, send the queue in order
                </StepLine>
                <StepLine n={5} color={CACHE.l2}>
                  Re-read each guard from L2, then apply the batch with its changelog event, up to 3 tries
                </StepLine>
                <StepLine n={6} color={CACHE.l2}>
                  Followers in other processes see the event and re-read the record
                </StepLine>
                <Note style={{ marginTop: 14 }}>A failed op goes to OnError and stays at the head of the queue. L1 keeps serving.</Note>
              </Card>
            </div>

            <div style={{ display: 'flex', justifyContent: 'center', marginTop: 28 }}>
              <Mono size={12} color={NIGHT.muted}>{'collection.Options[Run]{ WriteBack: &collection.WriteBack{QueueSize: 1024, FlushInterval: 100 * time.Millisecond} }'}</Mono>
            </div>

            <Arrow from={id('put')} to={id('overlay')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.l1)} labels={{ middle: <EdgeLabel>2 · queue</EdgeLabel> }} />
            <Arrow from={id('overlay')} to={id('l2')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.l2)} labels={{ middle: <EdgeLabel>4 · flush</EdgeLabel> }} />
          </>
        )}
      </Diagram>
    </div>
  );
}
