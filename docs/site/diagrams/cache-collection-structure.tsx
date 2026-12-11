// @live
// Collection data structures: the record type and its index tags, what one
// process holds (L1 values, a per-scope index of members and postings, the
// follower cursor) and the keys L2 holds under the {namespace} hash tag.
// Render with: make docs-site-diagrams
import { Arrow, Diagram } from '@flanksource/facet';
import { Card, canvas, Line, NIGHT, Title } from './night';
import { Band, CACHE, EdgeLabel, Field, Fields, flow, Mono } from './cache-kit';

export default function CollectionStructure() {
  return (
    <div style={canvas(1200, '48px 48px')}>
      <Diagram className="relative">
        {(id) => (
          <>
            <Card id={id('type')} label="record type" color={CACHE.surface} width={1104}>
              <div style={{ display: 'flex', gap: 48, alignItems: 'flex-start' }}>
                <div>
                  <Mono color={NIGHT.muted}>type Run struct {'{'}</Mono>
                  <Mono>{'  ID          string    `json:"id"`'}</Mono>
                  <Mono>{'  Environment string    `json:"environment"`'}</Mono>
                  <Mono>{'  Status      string    `json:"status" index:"-"`'}</Mono>
                  <Mono>{'  Labels      []string  `json:"labels" index:"-,multi"`'}</Mono>
                  <Mono>{'  StartedAt   time.Time `json:"startedAt" index:"-,sort"`'}</Mono>
                  <Mono color={NIGHT.muted}>{'}'}</Mono>
                </div>
                <div style={{ flex: 1 }}>
                  <Fields>
                    <Field name="ID(run)" note="the record's id within its scope" />
                    <Field name="Scope(run)" note="Environment: dev, qa, prod … one index per scope" />
                    <Field name="status" type="equality" note="filed under one value" />
                    <Field name="labels" type="equality, multi" note="filed under each element" />
                    <Field name="startedAt" type="sort" note="the order, and the L2 membership score" />
                  </Fields>
                </div>
              </div>
            </Card>

            <div style={{ display: 'flex', justifyContent: 'space-between', marginTop: 64 }}>
              <Band label="This process" color={CACHE.l1} style={{ width: 480, boxSizing: 'border-box' }}>
                <div style={{ display: 'flex', flexDirection: 'column', gap: 36 }}>
                  <Card id={id('l1')} label="L1 values" color={CACHE.l1} width={430}>
                    <Title size={17}>memory.Cache[*entry[T]]</Title>
                    <Line>Bounded by Options.Memory. A record in L1 skips L2 and decoding.</Line>
                    <Fields>
                      <Field name="{ns}:r:prod:r42" color={CACHE.l1} />
                      <Field name="  value" type="T" note="the decoded record" />
                      <Field name="  revision" type="uint64" note="from L2" />
                      <Field name="  stale" type="bool" note="MarkStale: re-read on Get" />
                    </Fields>
                  </Card>
                  <Card id={id('index')} label="scope index" color={CACHE.l1} width={430}>
                    <Title size={17}>scopeState, one per loaded scope</Title>
                    <Line>Built on first query of the scope. Holds every resident record, even ones L1 evicted.</Line>
                    <Fields>
                      <Field name="members" type="map[id]member" />
                      <Field name="  r42" note="rev 7 · sort 1764547200000" />
                      <Field name="  r42.values" note="status:[failed] labels:[smoke gl]" />
                      <Field name="postings" type="index → value → ids" />
                      <Field name="  status" note="failed:{r42 r9} passed:{r1 …}" />
                      <Field name="  labels" note="smoke:{r42 r1} gl:{r42}" />
                    </Fields>
                  </Card>
                  <Card id={id('follower')} label="follower" color={CACHE.l1} width={430}>
                    <Title size={17}>changelog cursor</Title>
                    <Line>Tails {'{ns}'}:changes and re-reads every record this process holds that another process changed.</Line>
                  </Card>
                </div>
              </Band>

              <Band label="L2 · one hash slot per namespace" color={CACHE.l2} style={{ width: 540, boxSizing: 'border-box' }}>
                <div style={{ display: 'flex', flexDirection: 'column', gap: 22 }}>
                  <Card id={id('r')} label="payload · string" color={CACHE.l2} width={490}>
                    <Mono color={CACHE.l2}>{'{ns}:r:<scope>:<id>'}</Mono>
                    <Line>"7\n" + zstd(json(record)): the revision and the value in one read. Expires after TTL, or at anchor + ttl-l2.</Line>
                  </Card>
                  <Card id={id('v')} label="revision · string" color={CACHE.l2} width={490}>
                    <Mono color={CACHE.l2}>{'{ns}:v:<scope>:<id>'}</Mono>
                    <Line>The guard every write checks. It outlives a delete as a tombstone, so a re-created record never reuses a revision.</Line>
                  </Card>
                  <Card id={id('m')} label="membership · sorted set" color={CACHE.l2} width={490}>
                    <Mono color={CACHE.l2}>{'{ns}:m:<scope>   {ns}:scopes'}</Mono>
                    <Line>The scope's ids scored by the sort index, or by the expiry anchor in ms; and every scope name.</Line>
                  </Card>
                  <Card id={id('idx')} label="snapshot · string" color={CACHE.l2} width={490}>
                    <Mono color={CACHE.l2}>{'{ns}:idx:<scope>  …:cursor  …:writer'}</Mono>
                    <Line>zstd(json({'{schema, cursor, members}'})), its cursor guard and the writer lease.</Line>
                  </Card>
                  <Card id={id('changes')} label="changelog · stream" color={CACHE.l2} width={490}>
                    <Mono color={CACHE.l2}>{'{ns}:changes'}</Mono>
                    <Line>{'{kind, key: scope/id, revision, at}'}, trimmed to ChangeRetention events.</Line>
                  </Card>
                </div>
              </Band>
            </div>

            <Arrow from={id('r')} to={id('l1')} startAnchor="left" endAnchor="right" {...flow(CACHE.l1)} labels={{ middle: <EdgeLabel>Get, MGET</EdgeLabel> }} />
            <Arrow from={id('m')} to={id('index')} startAnchor="left" endAnchor={{ position: 'right', offset: { y: -40 } }} {...flow(CACHE.l1)} labels={{ middle: <EdgeLabel>rebuild</EdgeLabel> }} />
            <Arrow from={id('idx')} to={id('index')} startAnchor="left" endAnchor={{ position: 'right', offset: { y: 40 } }} {...flow(CACHE.l1)} labels={{ middle: <EdgeLabel>snapshot</EdgeLabel> }} />
            <Arrow from={id('changes')} to={id('follower')} startAnchor="left" endAnchor="right" {...flow(CACHE.l1)} labels={{ middle: <EdgeLabel>XREAD</EdgeLabel> }} />
          </>
        )}
      </Diagram>
    </div>
  );
}
