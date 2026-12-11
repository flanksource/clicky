// @live
// Core concepts: entities and hand-written commands both end up in the cobra
// command tree (entities through GenerateCLI), and every surface is a
// projection of that tree: the CLI, the rpc executor with its OpenAPI document
// (which the clicky-ui explorer reads) and the MCP tools. Every surface reduces
// a call to the same flag map. Render with: make docs-site-diagrams
import type { ReactNode } from 'react';
import { Arrow, Diagram } from '@flanksource/facet';
import { Mcp, Swagger } from '@flanksource/icons/mi';
import { UiBraces, UiLayoutDashboard, UiTerminal } from '@flanksource/clicky-ui/icons';
import { Card, ClickyMark, canvas, hubStyle, ICON, IconTile, Line, NIGHT, row, Title } from './night';
import { Code, EdgeLabel, Mono } from './cache-kit';

const COL = 290;
const GAP = 117;
const flow = (color: string) => ({ color, strokeWidth: 2, dashness: { animation: 1 } });

function Row({ children, marginTop = 0 }: { children: ReactNode; marginTop?: number }) {
  return <div style={{ display: 'flex', gap: GAP, alignItems: 'center', marginTop }}>{children}</div>;
}

const Empty = () => <div style={{ width: COL, flexShrink: 0 }} />;

function Surface({ id, label, icon, brand, title, children }: { id: string; label: string; icon: ReactNode; brand?: boolean; title: string; children: ReactNode }) {
  return (
    <Card id={id} label={label} color={NIGHT.orange} width={COL}>
      <div style={row(12)}>
        <IconTile color={NIGHT.orange} brand={brand}>
          {icon}
        </IconTile>
        <Title>{title}</Title>
      </div>
      <Line>{children}</Line>
    </Card>
  );
}

export default function ConceptsRegistry() {
  return (
    <div style={canvas(1200, '56px 48px')}>
      <Diagram className="relative">
        {(id) => (
          <>
            <Row>
              <Card id={id('entity')} label="entities" color={NIGHT.green} width={COL}>
                <Title>
                  <Code>NewEntity(...).Register()</Code>
                </Title>
                <Line>Typed list, get, create, update, delete, actions and filters</Line>
              </Card>
              <Card id={id('command')} label="commands" color={NIGHT.green} width={COL}>
                <Title>
                  <Code>AddCommand · RegisterSubCommand</Code>
                </Title>
                <Line>Operations that are not an entity's CRUD</Line>
              </Card>
              <Card id={id('flags')} label="the contract" color={NIGHT.purple} width={COL}>
                <div style={row(12)}>
                  <IconTile color={NIGHT.purple}>
                    <UiBraces style={ICON} />
                  </IconTile>
                  <Title>One flag map</Title>
                </div>
                <div style={{ marginTop: 12 }}>
                  <Mono size={12} color={NIGHT.purple}>{'(ctx, flags map[string]string,'}</Mono>
                  <Mono size={12} color={NIGHT.purple}>{'      args []string)'}</Mono>
                </div>
                <Line>Every surface builds it; BuildOpts[T] decodes it into your struct with the same flag: tags</Line>
              </Card>
            </Row>

            <Row marginTop={64}>
              <div id={id('registry')} style={{ ...hubStyle, width: COL, boxSizing: 'border-box' }}>
                <ClickyMark size={48} />
                <div style={{ fontSize: 20, fontWeight: 700, color: NIGHT.text }}>entity registry</div>
                <div style={{ fontSize: 14, lineHeight: 1.45, textAlign: 'center', color: NIGHT.muted }}>Entities, operations, filters and lookups</div>
              </div>
              <Card id={id('tree')} label="cobra command tree" color={NIGHT.rail} width={COL}>
                <div style={row(12)}>
                  <IconTile color={NIGHT.rail}>
                    <UiTerminal style={ICON} />
                  </IconTile>
                  <Title>One command per operation</Title>
                </div>
                <Line>The single source every surface projects</Line>
              </Card>
              <Empty />
            </Row>

            <Row marginTop={72}>
              <Surface id={id('cli')} label="cli" icon={<UiTerminal style={ICON} />} title="CLI">
                Subcommands, typed flags, completion and -i forms
              </Surface>
              <Surface id={id('rpc')} label="http" icon={<Swagger style={ICON} />} brand title="OpenAPI + /api/v1">
                The rpc executor runs the same command for each route
              </Surface>
              <Surface id={id('mcp')} label="mcp" icon={<Mcp style={ICON} />} brand title="MCP tools">
                One tool per operation for AI assistants
              </Surface>
            </Row>

            <Row marginTop={56}>
              <Empty />
              <Surface id={id('ui')} label="web ui" icon={<UiLayoutDashboard style={ICON} />} title="clicky-ui explorer">
                Tables, filter bars and action buttons from x-clicky metadata
              </Surface>
              <Empty />
            </Row>

            <Arrow from={id('entity')} to={id('registry')} startAnchor="bottom" endAnchor="top" path="straight" {...flow(NIGHT.green)} />
            <Arrow from={id('command')} to={id('tree')} startAnchor={{ position: 'bottom', offset: { x: 80 } }} endAnchor={{ position: 'top', offset: { x: 80 } }} path="straight" {...flow(NIGHT.green)} />
            <Arrow from={id('registry')} to={id('tree')} startAnchor="right" endAnchor="left" path="straight" color={NIGHT.rail} strokeWidth={3} dashness={{ animation: 1 }} labels={{ middle: <EdgeLabel>GenerateCLI</EdgeLabel> }} />
            <Arrow from={id('tree')} to={id('cli')} startAnchor={{ position: 'bottom', offset: { x: -100 } }} endAnchor="top" {...flow(NIGHT.orange)} />
            <Arrow from={id('tree')} to={id('rpc')} startAnchor="bottom" endAnchor="top" path="straight" {...flow(NIGHT.orange)} />
            <Arrow from={id('tree')} to={id('mcp')} startAnchor={{ position: 'bottom', offset: { x: 100 } }} endAnchor="top" {...flow(NIGHT.orange)} />
            <Arrow from={id('rpc')} to={id('ui')} startAnchor="bottom" endAnchor="top" path="straight" {...flow(NIGHT.orange)} labels={{ middle: <EdgeLabel>openapi.json</EdgeLabel> }} />
          </>
        )}
      </Diagram>
    </div>
  );
}
