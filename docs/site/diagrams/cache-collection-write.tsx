// @live
// Collection write path: process A's Put commits one guarded L2 batch with its
// changelog event; process B's follower reads the event and re-reads the
// record. Render with: make docs-site-diagrams
import { Arrow, Diagram } from '@flanksource/facet';
import { Card, canvas, Line, NIGHT, Title } from './night';
import { CACHE, Code, EdgeLabel, flow, Mono, Note, StepLine } from './cache-kit';

export default function CollectionWrite() {
  return (
    <div style={canvas(1320, '48px 48px')}>
      <Diagram className="relative">
        {(id) => (
          <>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <Card id={id('writer')} label="process A · Put(run)" color={CACHE.surface} width={330}>
              <Title size={17}>Write through</Title>
              <StepLine n={1} color={CACHE.surface}>
                Read the revision <Mono size={12}>GET {'{ns}'}:v:prod:r42 → 6</Mono>
              </StepLine>
              <StepLine n={2} color={CACHE.surface}>
                File the id first, so no reader misses it <Mono size={12}>ZADD :scopes, :m:prod · EXPIRE</Mono>
              </StepLine>
              <StepLine n={3} color={CACHE.surface}>
                Commit the guarded batch in one script call
              </StepLine>
              <StepLine n={4} color={CACHE.surface}>
                Observe: L1, the scope index, then <Code>Listen</Code> callbacks
              </StepLine>
              <Note style={{ marginTop: 14 }}>A guard miss means another writer won: back off with jitter and retry from step 1, up to 12 times, then ErrConflict.</Note>
            </Card>

            <div id={id('l2')} style={{ width: 300 }}>
              <Card id={id('batch')} label="L2 · one Lua call" color={CACHE.l2} width={300}>
                <Title size={17}>Guarded batch</Title>
                <Line>Applies all of it or none of it.</Line>
                <div style={{ marginTop: 12 }}>
                  <Mono size={12} color={NIGHT.muted}>guard</Mono>
                  <Mono size={12} color={CACHE.l2}>{'  :v:prod:r42 == "6"'}</Mono>
                  <Mono size={12} color={NIGHT.muted}>then</Mono>
                  <Mono size={12} color={CACHE.l2}>{'  SET :v:prod:r42 "7"'}</Mono>
                  <Mono size={12} color={CACHE.l2}>{'  SET :r:prod:r42 "7\\n"+zstd(json)'}</Mono>
                  <Mono size={12} color={CACHE.l2}>{'  XADD :changes updated prod/r42 7'}</Mono>
                  <Mono size={12} color={CACHE.l2}>{'  XTRIM to ChangeRetention'}</Mono>
                </div>
              </Card>
            </div>

            <Card id={id('reader')} label="process B · follower" color={CACHE.l1} width={330}>
              <Title size={17}>Follow the changelog</Title>
              <StepLine n={5} color={CACHE.l1}>
                Block for events after its cursor <Mono size={12}>XREAD BLOCK 5000</Mono>
              </StepLine>
              <StepLine n={6} color={CACHE.l1}>
                Skip records it does not hold: neither in L1 nor in a loaded scope
              </StepLine>
              <StepLine n={7} color={CACHE.l1}>
                Re-read the record <Mono size={12}>GET {'{ns}'}:r:prod:r42</Mono>
              </StepLine>
              <StepLine n={8} color={CACHE.l1}>
                Apply it when its revision differs from what B holds, then call B's listeners
              </StepLine>
              <Note style={{ marginTop: 14 }}>A cursor trimmed out of the log drops B's L1 and indexes; they reload from L2 on the next read.</Note>
            </Card>
          </div>
          <Arrow from={id('writer')} to={id('batch')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.surface)} labels={{ middle: <EdgeLabel>3 · EVALSHA</EdgeLabel> }} />
          <Arrow from={id('batch')} to={id('reader')} startAnchor={{ position: 'right', offset: { y: -40 } }} endAnchor={{ position: 'left', offset: { y: -40 } }} path="straight" {...flow(CACHE.l1)} labels={{ middle: <EdgeLabel>5 · event</EdgeLabel> }} />
          <Arrow from={id('reader')} to={id('batch')} startAnchor={{ position: 'left', offset: { y: 40 } }} endAnchor={{ position: 'right', offset: { y: 40 } }} path="straight" {...flow(CACHE.l1)} labels={{ middle: <EdgeLabel>7 · GET</EdgeLabel> }} />
          </>
        )}
      </Diagram>
    </div>
  );
}
