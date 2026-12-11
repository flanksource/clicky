// @live
// swr.Cache: the shared-tier keys of one scope, the Lookup path through the
// heads, the local in-memory tier and the bodies, and the freshness timeline the
// Policy sets on each publication. Render with: make docs-site-diagrams
import type { ReactNode } from 'react';
import { Arrow, Diagram } from '@flanksource/facet';
import { Card, canvas, Line, MONO, NIGHT, Title } from './night';
import { Band, CACHE, EdgeLabel, Field, Fields, flow, Mono, Note, StepLine } from './cache-kit';

function Segment({ color, bar = color, width, label, children }: { color: string; bar?: string; width: number; label: string; children: ReactNode }) {
  return (
    <div style={{ width }}>
      <div style={{ height: 14, borderRadius: 4, backgroundColor: bar }} />
      <div style={{ marginTop: 10, fontFamily: MONO, fontSize: 12, fontWeight: 600, letterSpacing: '0.1em', textTransform: 'uppercase', color }}>{label}</div>
      <div style={{ marginTop: 4, fontSize: 13, lineHeight: 1.45, color: NIGHT.muted }}>{children}</div>
    </div>
  );
}

export default function SwrStructure() {
  return (
    <div style={canvas(1320, '48px 48px')}>
      <Diagram className="relative">
        {(id) => (
          <>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <Band label="shared tier · one scope" color={CACHE.l2} style={{ width: 600, boxSizing: 'border-box' }}>
                <div style={{ display: 'flex', flexDirection: 'column', gap: 26 }}>
                  <Card id={id('head')} label="head · JSON, one per id" color={CACHE.l2} width={550}>
                    <Mono color={CACHE.l2}>{'<prefix>:{sha(prefix,group)}:head:sha(id)'}</Mono>
                    <Fields>
                      <Field name="revision, publication" note="which body is current" />
                      <Field name="validatedAt, changedAt, stable" note="drive the adaptive windows" />
                      <Field name="freshUntil, serveUntil" note="the timeline below" />
                      <Field name="deleted, fence" note="tombstone; invalidation marker" />
                    </Fields>
                  </Card>
                  <Card id={id('body')} label="body · versioned frame" color={CACHE.l2} width={550}>
                    <Mono color={CACHE.l2}>{'<prefix>:data:sha(group,id):sha(revision):<publication>'}</Mono>
                    <Line>JSON, zstd from CompressAt (64 KiB). A new publication writes a new key, so a reader never sees a half-replaced body.</Line>
                  </Card>
                  <Card id={id('changes')} label="changelog · stream" color={CACHE.l2} width={550}>
                    <Mono color={CACHE.l2}>{'<prefix>:{sha(prefix,group)}:changes'}</Mono>
                    <Line>With ChangeLogLimit: added, updated, removed, in the same atomic write as the head.</Line>
                  </Card>
                </div>
              </Band>

              <Card id={id('lookup')} label="Lookup(ctx, scope, ids ≤ 100)" color={CACHE.l1} width={500}>
                <Title size={17}>Heads first, bodies only when needed</Title>
                <StepLine n={1} color={CACHE.l1}>
                  MGET the heads: up to 1,000 per round trip on Valkey
                </StepLine>
                <StepLine n={2} color={CACHE.l1}>
                  Drop deleted ids and those past serveUntil
                </StepLine>
                <StepLine n={3} color={CACHE.l1}>
                  Serve bodies from the local in-memory tier, keyed by body key, so a new revision never hits an old entry
                </StepLine>
                <StepLine n={4} color={CACHE.l1}>
                  MGET the other bodies, decode once and promote them to the local tier until the earlier of validatedAt + MaxLocalAge and serveUntil
                </StepLine>
                <StepLine n={5} color={CACHE.l1}>
                  On a tier miss, run the Preload policy for the scope's inventory
                </StepLine>
                <Note style={{ marginTop: 14 }}>Each result carries State fresh or stale and its Tier; the caller decides whether to serve stale data and when to Revalidate.</Note>
              </Card>
            </div>

            <Band label="Policy · one publication's timeline" color={CACHE.surface} style={{ marginTop: 48 }}>
              <div style={{ display: 'flex', gap: 6, alignItems: 'flex-start' }}>
                <Segment color={NIGHT.green} width={360} label="fresh">
                  validatedAt → freshUntil: FreshFor, multiplied per band once the revision has held still, up to MaxFreshFor
                </Segment>
                <Segment color={NIGHT.orange} width={420} label="stale">
                  freshUntil → serveUntil: StaleFor, or the band's StaleFor; Revalidate in the background
                </Segment>
                <Segment color={NIGHT.muted} bar={NIGHT.edge} width={340} label="miss">
                  Past serveUntil, capped at validatedAt + MaxSharedAge: Lookup omits the id
                </Segment>
              </div>
            </Band>

            <Arrow from={id('head')} to={id('lookup')} startAnchor="right" endAnchor={{ position: 'left', offset: { y: -60 } }} {...flow(CACHE.l1)} labels={{ middle: <EdgeLabel>1 · MGET</EdgeLabel> }} />
            <Arrow from={id('body')} to={id('lookup')} startAnchor="right" endAnchor={{ position: 'left', offset: { y: 60 } }} {...flow(CACHE.l1)} labels={{ middle: <EdgeLabel>4 · MGET</EdgeLabel> }} />
          </>
        )}
      </Diagram>
    </div>
  );
}
