// Ported from Magic UI (MIT): https://magicui.design/docs/components/border-beam
// House adaptation: hidden under prefers-reduced-motion. The beam moves along
// offset-distance, which MotionConfig reducedMotion="user" does not stop; a CSS
// guard keeps server and client markup identical, so hydration never diverges.
import type { CSSProperties } from 'react';
import { domAnimation, LazyMotion, type MotionStyle, type Transition } from 'motion/react';
import * as m from 'motion/react-m';
import { cn } from './utils';

interface BorderBeamProps {
  size?: number;
  duration?: number;
  delay?: number;
  colorFrom?: string;
  colorTo?: string;
  transition?: Transition;
  className?: string;
  style?: CSSProperties;
  reverse?: boolean;
  initialOffset?: number;
  borderWidth?: number;
}

export const BorderBeam = ({
  className,
  size = 50,
  delay = 0,
  duration = 6,
  colorFrom = '#6366f1',
  colorTo = '#a855f7',
  transition,
  style,
  reverse = false,
  initialOffset = 0,
  borderWidth = 1,
}: BorderBeamProps) => {
  return (
    <div
      aria-hidden="true"
      className="pointer-events-none absolute inset-0 rounded-[inherit] motion-reduce:hidden border-(length:--border-beam-width) border-transparent mask-[linear-gradient(transparent,transparent),linear-gradient(#000,#000)] mask-intersect [mask-clip:padding-box,border-box]"
      style={{ '--border-beam-width': `${borderWidth}px` } as CSSProperties}
    >
      <LazyMotion features={domAnimation}>
        <m.div
          className={cn('absolute aspect-square', 'bg-linear-to-l from-(--color-from) via-(--color-to) to-transparent', className)}
          style={
            {
              width: size,
              offsetPath: `rect(0 auto auto 0 round ${size}px)`,
              '--color-from': colorFrom,
              '--color-to': colorTo,
              ...style,
            } as MotionStyle
          }
          initial={{ offsetDistance: `${initialOffset}%` }}
          animate={{
            offsetDistance: reverse
              ? [`${100 - initialOffset}%`, `${-initialOffset}%`]
              : [`${initialOffset}%`, `${100 + initialOffset}%`],
          }}
          transition={{ repeat: Infinity, ease: 'linear', duration, delay: -delay, ...transition }}
        />
      </LazyMotion>
    </div>
  );
};
