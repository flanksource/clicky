// @live
// Cache registry: one GET of a resource parses PostgREST-style parameters,
// compiles them to CEL once, filters the rows the resource authorizes, then
// orders, pages and projects them. Lookups and the SSE change feed sit beside
// it. Render with: make docs-site-diagrams
import type { ReactNode } from 'react';
import { Arrow, Diagram } from '@flanksource/facet';
import { Card, Chip, Chips, canvas, Line, Title } from './night';
import { Band, CACHE, Code, flow, Mono } from './cache-kit';

function Stage({ id, n, title, color, children }: { id: string; n: number; title: string; color: string; children: ReactNode }) {
  return (
    <Card id={id} label={`step ${n}`} color={color} width={218}>
      <Title size={16}>{title}</Title>
      <Line size={13}>{children}</Line>
    </Card>
  );
}

export default function RegistryFlow() {
  return (
    <div style={canvas(1320, '48px 48px')}>
      <Diagram className="relative">
        {(id) => (
          <>
            <Card id={id('request')} label="request" color={CACHE.surface} width={1224}>
              <Mono>{'GET /cache-data/repos?name=ilike.web*&stars=gte.10&created_at.filter=>now-7d&order=stars.desc&select=name,stars&limit=25'}</Mono>
              <Mono color={CACHE.surface}>{'Prefer: count=exact'}</Mono>
            </Card>

            <Band label="query" color={CACHE.surface} style={{ marginTop: 56 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'stretch' }}>
                <Stage id={id('parse')} n={1} title="Parse" color={CACHE.surface}>
                  PostgREST operators, <Code>and=()</Code>/<Code>or=()</Code>, <Code>.filter</Code> patterns and date math against one request-time now
                </Stage>
                <Stage id={id('compile')} n={2} title="Compile to CEL" color={CACHE.surface}>
                  One program per filter, kept in a process-wide LRU of 256 and reused across pages, orders and projections
                </Stage>
                <Stage id={id('rows')} n={3} title="Rows(ctx)" color={CACHE.source}>
                  Your function yields only what the caller may read. fs.ErrPermission → 403, fs.ErrNotExist → 404
                </Stage>
                <Stage id={id('eval')} n={4} title="Filter" color={CACHE.surface}>
                  Evaluate the program against each row's JSON fields: Go fields by their json tags, maps by key
                </Stage>
                <Stage id={id('page')} n={5} title="Order, page, select" color={CACHE.surface}>
                  Sort, then offset and limit (≤ 1,000), then project. Content-Range carries the exact count
                </Stage>
              </div>
            </Band>

            <div style={{ display: 'flex', justifyContent: 'space-between', marginTop: 48 }}>
              <Card id={id('lookup')} label="GET {prefix}/{resource}/{id}" color={CACHE.l1} width={590}>
                <Title size={17}>Lookup(ctx, id)</Title>
                <Line>One row as JSON. Report a row the caller may not read as not found, so lookups reveal nothing the rows hide.</Line>
              </Card>
              <Card id={id('changes')} label="GET {prefix}/{resource}/changes" color={CACHE.l2} width={590}>
                <Title size={17}>Changes(ctx) → cache.ChangeFeed</Title>
                <Line>Server-sent events from the scope's changelog, filtered by Allow. Resume with Last-Event-ID or ?after=cursor.</Line>
                <Chips>
                  <Chip color={CACHE.l2}>added</Chip>
                  <Chip color={CACHE.l2}>updated</Chip>
                  <Chip color={CACHE.l2}>removed</Chip>
                  <Chip>410 / reset when the cursor was trimmed</Chip>
                </Chips>
              </Card>
            </div>

            <Arrow from={id('request')} to={id('parse')} startAnchor={{ position: 'bottom', offset: { x: -409 } }} endAnchor={{ position: "top", offset: { x: 70 } }} path="straight" {...flow(CACHE.surface)} />
            <Arrow from={id('parse')} to={id('compile')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.surface)} />
            <Arrow from={id('compile')} to={id('rows')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.surface)} />
            <Arrow from={id('rows')} to={id('eval')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.surface)} />
            <Arrow from={id('eval')} to={id('page')} startAnchor="right" endAnchor="left" path="straight" {...flow(CACHE.surface)} />
          </>
        )}
      </Diagram>
    </div>
  );
}
