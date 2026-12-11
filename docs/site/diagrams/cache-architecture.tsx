// @live
// Cache architecture: the three caches, the surfaces that serve them, the
// store contracts they are written against and the backends that implement
// those contracts. For the cache guide's overview page.
// Render with: make docs-site-diagrams
import type { CSSProperties } from 'react';
import { Arrow, Diagram } from '@flanksource/facet';
import { Card, Chip, Chips, canvas, Line, NIGHT, Title } from './night';
import { Band, CACHE, EdgeLabel, flow } from './cache-kit';

const ROW: CSSProperties = { display: 'flex', justifyContent: 'space-between', gap: 28 };
const W = 336;

function Implements({ names }: { names: string[] }) {
  return (
    <Chips>
      <Chip color={NIGHT.muted}>implements</Chip>
      {names.map((name) => (
        <Chip key={name} color={CACHE.contract}>
          {name}
        </Chip>
      ))}
    </Chips>
  );
}

export default function CacheArchitecture() {
  return (
    <div style={canvas(1200, '48px 48px')}>
      <Diagram className="relative">
        {(id) => (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 64 }}>
            <Band label="Serve" color={CACHE.surface}>
              <div style={ROW}>
                <Card id={id('registry')} label="HTTP" color={CACHE.surface} width={W}>
                  <Title size={17}>registry resources</Title>
                  <Line>PostgREST-style filters compiled to CEL, a row lookup and an SSE change feed</Line>
                  <Chips>
                    <Chip>/cache-data/{'{resource}'}</Chip>
                    <Chip>/{'{id}'}</Chip>
                    <Chip>/changes</Chip>
                  </Chips>
                </Card>
                <Card id={id('entity')} label="Entity" color={CACHE.surface} width={W}>
                  <Title size={17}>clicky entity list</Title>
                  <Line>collection.List and Filters back a CLI command, REST route and explorer table</Line>
                  <Chips>
                    <Chip>collection.List</Chip>
                    <Chip>collection.Filters</Chip>
                  </Chips>
                </Card>
                <Card id={id('listen')} label="In process" color={CACHE.surface} width={W}>
                  <Title size={17}>listeners and feeds</Title>
                  <Line>Callbacks after each change lands in L1, and the changelog as a feed</Line>
                  <Chips>
                    <Chip>Listen(fn)</Chip>
                    <Chip>Changes()</Chip>
                  </Chips>
                </Card>
              </div>
            </Band>

            <Band label="Cache" color={CACHE.l1}>
              <div style={ROW}>
                <Card id={id('memory')} label="memory" color={CACHE.l1} width={W}>
                  <Title size={17}>memory.Cache[V]</Title>
                  <Line>One process. Typed values in memory, a B-tree key index for ordered ranges, byte and entry limits</Line>
                  <Chips>
                    <Chip>Get</Chip>
                    <Chip>Range</Chip>
                    <Chip>GetOrLoad</Chip>
                    <Chip>EncodedCache</Chip>
                  </Chips>
                </Card>
                <Card id={id('collection')} label="collection" color={CACHE.l1} width={W}>
                  <Title size={17}>collection.Collection[T]</Title>
                  <Line>Typed records in an L1 over a shared L2, with secondary indexes and a changelog every process follows</Line>
                  <Chips>
                    <Chip>Put</Chip>
                    <Chip>Update</Chip>
                    <Chip>Query</Chip>
                    <Chip>Counts</Chip>
                  </Chips>
                </Card>
                <Card id={id('swr')} label="swr" color={CACHE.l1} width={W}>
                  <Title size={17}>swr.Cache[T]</Title>
                  <Line>Revisioned snapshots of another system, served fresh then stale, with adaptive refresh windows</Line>
                  <Chips>
                    <Chip>Lookup</Chip>
                    <Chip>Revalidate</Chip>
                    <Chip>Invalidate</Chip>
                  </Chips>
                </Card>
              </div>
            </Band>

            <Band label="Contracts" color={CACHE.contract}>
              <div style={ROW}>
                <Card id={id('store')} label="cache.Store" color={CACHE.contract} width={W}>
                  <Title size={17}>strings and sorted sets</Title>
                  <Line>Get, Set, MGet, Del, Expire and ZAdd, ZRangeByScore and the rest of a Redis-shaped subset</Line>
                </Card>
                <Card id={id('changestore')} label="cache.ChangeStore" color={CACHE.contract} width={W}>
                  <Title size={17}>guarded batches and a log</Title>
                  <Line>Apply commits guarded writes and changelog events at once; ReadChanges and WatchChanges replay them</Line>
                </Card>
                <Card id={id('browser')} label="cache.Browser" color={CACHE.contract} width={W}>
                  <Title size={17}>keyspace admin</Title>
                  <Line>Prefix tree, key detail, search, stats and deletes, mounted at /cache/*</Line>
                </Card>
              </div>
            </Band>

            <Band label="Backends" color={CACHE.l2}>
              <div style={ROW}>
                <Card id={id('newmemory')} label="in process" color={CACHE.l2} width={W}>
                  <Title size={17}>cache.NewMemory()</Title>
                  <Line>Maps behind one mutex. The default L2 for CLIs, tests and single-process servers</Line>
                  <Implements names={['Store', 'ChangeStore']} />
                </Card>
                <Card id={id('memstore')} label="in process" color={CACHE.l2} width={W}>
                  <Title size={17}>memory.New()</Title>
                  <Line>An in-process cache.Store with ordered key ranges and capacity limits</Line>
                  <Implements names={['Store']} />
                </Card>
                <Card id={id('valkey')} label="shared" color={CACHE.l2} width={W}>
                  <Title size={17}>valkey.NewStore(client)</Title>
                  <Line>Redis or Valkey. Lua scripts for guarded batches, Streams for the changelog</Line>
                  <Implements names={['Store', 'ChangeStore', 'ChangeWatcher', 'Browser']} />
                </Card>
              </div>
            </Band>

            <Arrow from={id('memory')} to={id('registry')} startAnchor="top" endAnchor="bottom" path="straight" {...flow(CACHE.surface)} labels={{ middle: <EdgeLabel>Rows</EdgeLabel> }} />
            <Arrow from={id('collection')} to={id('entity')} startAnchor="top" endAnchor="bottom" path="straight" {...flow(CACHE.surface)} />
            <Arrow from={id('collection')} to={id('registry')} startAnchor={{ position: 'left', offset: { y: -50 } }} endAnchor={{ position: 'bottom', offset: { x: 110 } }} {...flow(CACHE.surface)} labels={{ middle: <EdgeLabel>Resource</EdgeLabel> }} />
            <Arrow from={id('collection')} to={id('listen')} startAnchor={{ position: 'top', offset: { x: 110 } }} endAnchor={{ position: 'bottom', offset: { x: -110 } }} {...flow(CACHE.surface)} />
            <Arrow from={id('swr')} to={id('listen')} startAnchor="top" endAnchor="bottom" path="straight" {...flow(CACHE.surface)} />

            <Arrow from={id('collection')} to={id('changestore')} startAnchor={{ position: 'bottom', offset: { x: 40 } }} endAnchor={{ position: 'top', offset: { x: 40 } }} path="straight" {...flow(CACHE.contract)} labels={{ middle: <EdgeLabel>L2</EdgeLabel> }} />
            <Arrow from={id('swr')} to={id('changestore')} startAnchor="bottom" endAnchor={{ position: 'top', offset: { x: 120 } }} {...flow(CACHE.contract)} labels={{ middle: <EdgeLabel>shared tier</EdgeLabel> }} />
          </div>
        )}
      </Diagram>
    </div>
  );
}
