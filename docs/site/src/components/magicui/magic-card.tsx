// Ported from Magic UI (MIT): https://magicui.design/docs/components/magic-card
// Gradient mode only; the upstream orb mode is not used on this site.
// House adaptation: the card surface is night-card (var(--color-card)), not the
// page canvas, so tiles read as raised surfaces with a hairline edge.
import { useCallback, useEffect, useRef, type PointerEvent, type ReactNode } from 'react';
import { domAnimation, LazyMotion, useMotionTemplate, useMotionValue } from 'motion/react';
import * as m from 'motion/react-m';
import { cn } from './utils';

interface MagicCardProps {
  children?: ReactNode;
  className?: string;
  gradientSize?: number;
  gradientColor?: string;
  gradientOpacity?: number;
  gradientFrom?: string;
  gradientTo?: string;
}

export function MagicCard({
  children,
  className,
  gradientSize = 200,
  gradientColor = '#1b2350',
  gradientOpacity = 0.8,
  gradientFrom = '#6366f1',
  gradientTo = '#a855f7',
}: MagicCardProps) {
  const mouseX = useMotionValue(-gradientSize);
  const mouseY = useMotionValue(-gradientSize);
  const gradientSizeRef = useRef(gradientSize);

  useEffect(() => {
    gradientSizeRef.current = gradientSize;
  }, [gradientSize]);

  const reset = useCallback(() => {
    const off = -gradientSizeRef.current;
    mouseX.set(off);
    mouseY.set(off);
  }, [mouseX, mouseY]);

  const handlePointerMove = useCallback(
    (e: PointerEvent<HTMLDivElement>) => {
      const rect = e.currentTarget.getBoundingClientRect();
      mouseX.set(e.clientX - rect.left);
      mouseY.set(e.clientY - rect.top);
    },
    [mouseX, mouseY],
  );

  useEffect(() => {
    reset();
  }, [reset]);

  useEffect(() => {
    const handleGlobalPointerOut = (e: globalThis.PointerEvent) => {
      if (!e.relatedTarget) reset();
    };
    const handleVisibility = () => {
      if (document.visibilityState !== 'visible') reset();
    };
    window.addEventListener('pointerout', handleGlobalPointerOut);
    window.addEventListener('blur', reset);
    document.addEventListener('visibilitychange', handleVisibility);
    return () => {
      window.removeEventListener('pointerout', handleGlobalPointerOut);
      window.removeEventListener('blur', reset);
      document.removeEventListener('visibilitychange', handleVisibility);
    };
  }, [reset]);

  return (
    <LazyMotion features={domAnimation}>
      <m.div
        className={cn('group relative isolate overflow-hidden rounded-[inherit] border border-transparent', className)}
        onPointerMove={handlePointerMove}
        onPointerLeave={reset}
        style={{
          background: useMotionTemplate`
            linear-gradient(var(--color-card) 0 0) padding-box,
            radial-gradient(${gradientSize}px circle at ${mouseX}px ${mouseY}px,
              ${gradientFrom},
              ${gradientTo},
              var(--color-border) 100%
            ) border-box
          `,
        }}
      >
        <div className="absolute inset-px z-20 rounded-[inherit] bg-card" />
        <m.div
          suppressHydrationWarning
          className="pointer-events-none absolute inset-px z-30 rounded-[inherit] opacity-0 transition-opacity duration-300 group-hover:opacity-100"
          style={{
            background: useMotionTemplate`
              radial-gradient(${gradientSize}px circle at ${mouseX}px ${mouseY}px,
                ${gradientColor},
                transparent 100%
              )
            `,
            opacity: gradientOpacity,
          }}
        />
        <div className="relative z-40 h-full">{children}</div>
      </m.div>
    </LazyMotion>
  );
}
