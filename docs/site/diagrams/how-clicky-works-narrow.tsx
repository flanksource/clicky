// @live
// How clicky works — the phone version of how-clicky-works.tsx. Same story,
// stacked top to bottom with larger type, so it stays readable when the page
// scales it to a 390px viewport.
// Render with: make docs-site-diagrams
import type { CSSProperties } from 'react';
import { Arrow, Diagram } from '@flanksource/facet';
import { Go, Mcp, Swagger } from '@flanksource/icons/mi';
import { UiLayoutDashboard, UiStack, UiTerminal } from '@flanksource/clicky-ui/icons';
import { Card, canvas, column, hubIconStyle, hubStyle, IconTile, Line, NIGHT, row, Title } from './night';

const ICON: CSSProperties = { width: 30, height: 30 };
const SURFACE: CSSProperties = { ...row(16), paddingTop: 14 };

export default function HowClickyWorksNarrow() {
  return (
    <div style={canvas(560, '44px 28px')}>
      <Diagram className="relative">
        {(id) => (
          <>
          <div style={{ ...column(64), alignItems: 'center' }}>
            <Card id={id('code')} label="Your Go code" color={NIGHT.green} width={504} labelSize={16}>
              <div style={row(16)}>
                <IconTile color={NIGHT.green} brand size={52}>
                  <Go style={ICON} />
                </IconTile>
                <Title size={26}>One registration</Title>
              </div>
              <Line size={19}>Handlers, flags, filters and actions</Line>
            </Card>

            <div id={id('registry')} style={{ ...hubStyle, width: 360 }}>
              <span style={hubIconStyle}>
                <UiStack style={{ width: 30, height: 30, color: NIGHT.text }} />
              </span>
              <div style={{ fontSize: 28, fontWeight: 700, color: NIGHT.text }}>clicky registry</div>
              <div style={{ fontSize: 19, lineHeight: 1.45, textAlign: 'center', textWrap: 'balance', color: NIGHT.muted }}>Every surface calls the same handlers</div>
            </div>

            <Card id={id('surfaces')} label="Surfaces" color={NIGHT.orange} width={504} labelSize={16}>
              <div style={SURFACE}>
                <IconTile color={NIGHT.orange} size={52}>
                  <UiTerminal style={ICON} />
                </IconTile>
                <Title size={24}>Cobra CLI commands</Title>
              </div>
              <div style={SURFACE}>
                <IconTile color={NIGHT.orange} brand size={52}>
                  <Swagger style={ICON} />
                </IconTile>
                <Title size={24}>REST routes and OpenAPI</Title>
              </div>
              <div style={SURFACE}>
                <IconTile color={NIGHT.orange} size={52}>
                  <UiLayoutDashboard style={ICON} />
                </IconTile>
                <Title size={24}>clicky-ui explorer</Title>
              </div>
              <div style={SURFACE}>
                <IconTile color={NIGHT.orange} brand size={52}>
                  <Mcp style={ICON} />
                </IconTile>
                <Title size={24}>MCP tools</Title>
              </div>
            </Card>
          </div>

          <Arrow from={id('code')} to={id('registry')} startAnchor="bottom" endAnchor="top" path="straight" color={NIGHT.rail} strokeWidth={3} dashness={{ animation: 1 }} />
          <Arrow from={id('registry')} to={id('surfaces')} startAnchor="bottom" endAnchor="top" path="straight" color={NIGHT.orange} strokeWidth={3} dashness={{ animation: 1 }} />
          </>
        )}
      </Diagram>
    </div>
  );
}
