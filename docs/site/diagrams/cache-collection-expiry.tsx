// @live
// Collection record lifetimes with an expiry anchor: both tiers count from a
// time the record carries, so a record leaves L1 and the index at anchor+ttl-l1
// and L2 at anchor+ttl-l2. Render with: make docs-site-diagrams
import type { ReactNode } from 'react';
import { Diagram } from '@flanksource/facet';
import { Card, canvas, MONO, NIGHT, Title } from './night';
import { Band, CACHE, Code, Mono, Note, StepLine } from './cache-kit';

function Segment({ color, bar = color, width, label, children }: { color: string; bar?: string; width: number; label: string; children: ReactNode }) {
  return (
    <div style={{ width }}>
      <div style={{ height: 14, borderRadius: 4, backgroundColor: bar }} />
      <div style={{ marginTop: 10, fontFamily: MONO, fontSize: 12, fontWeight: 600, letterSpacing: '0.1em', textTransform: 'uppercase', color }}>{label}</div>
      <div style={{ marginTop: 4, fontSize: 13, lineHeight: 1.45, color: NIGHT.muted }}>{children}</div>
    </div>
  );
}

function Tick({ children }: { children: ReactNode }) {
  return <div style={{ fontFamily: MONO, fontSize: 12, color: NIGHT.text, whiteSpace: 'nowrap' }}>{children}</div>;
}

export default function CollectionExpiry() {
  return (
    <div style={canvas(1320, '48px 48px')}>
      <Diagram className="relative">
        {() => (
          <>
            <div style={{ display: 'flex', gap: 28, alignItems: 'stretch' }}>
              <Card id="anchor" label="expiry anchor" color={CACHE.surface} width={400}>
                <Title size={17}>A time the record carries</Title>
                <div style={{ marginTop: 12 }}>
                  <Mono size={12} color={CACHE.surface}>{'StartedAt time.Time'}</Mono>
                  <Mono size={12} color={NIGHT.muted}>{'  `cache:"ttl-l1=24h,ttl-l2=720h"`'}</Mono>
                </div>
                <Note style={{ marginTop: 12 }}>One anchor per collection; TTL stays unset. ttl-l1 may not exceed ttl-l2.</Note>
              </Card>
              <Card id="write" label="each write" color={CACHE.l2} width={384}>
                <Title size={17}>Deadlines from the anchor</Title>
                <StepLine n={1} color={CACHE.l2}>
                  Payload, revision and membership expire at <Code>anchor + ttl-l2</Code>, an absolute PXAT
                </StepLine>
                <StepLine n={2} color={CACHE.l2}>
                  The membership set is scored by the anchor
                </StepLine>
              </Card>
              <Card id="query" label="Query.Since · Until" color={CACHE.l1} width={384}>
                <Title size={17}>Bound the anchor</Title>
                <StepLine n={3} color={CACHE.l1}>
                  A <Code>Since</Code> inside the L1 window is answered from the index
                </StepLine>
                <StepLine n={4} color={CACHE.l1}>
                  An older or zero one reads matching records from L2 by score, without keeping them in L1
                </StepLine>
              </Card>
            </div>

            <Band label="one record's lifetime" color={CACHE.surface} style={{ marginTop: 48 }}>
              <div style={{ position: 'relative', height: 18, marginBottom: 8 }}>
                <span style={{ position: 'absolute', left: 0 }}><Tick>▾ anchor</Tick></span>
                <span style={{ position: 'absolute', left: 456 }}><Tick>▾ anchor + ttl-l1</Tick></span>
                <span style={{ position: 'absolute', left: 912 }}><Tick>▾ anchor + ttl-l2</Tick></span>
              </div>
              <div style={{ display: 'flex', gap: 6, alignItems: 'flex-start' }}>
                <Segment color={CACHE.l1} width={450} label="hot · L1, index and L2">
                  Served from memory in every process that holds it
                </Segment>
                <Segment color={CACHE.l2} width={450} label="history · L2 only">
                  Every second the follower drops it from L1 and the index, without telling listeners. Since/Until queries still find it in L2
                </Segment>
                <Segment color={NIGHT.muted} bar={NIGHT.edge} width={264} label="gone">
                  L2 deleted it at its PXAT. A write this late fails with ErrExpired
                </Segment>
              </div>
            </Band>
          </>
        )}
      </Diagram>
    </div>
  );
}
