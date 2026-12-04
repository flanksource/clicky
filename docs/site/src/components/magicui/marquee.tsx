// Ported from Magic UI (MIT): https://magicui.design/docs/components/marquee
// House adaptations: the repeated copies are aria-hidden so assistive tech reads
// the list once, and under prefers-reduced-motion the first copy wraps onto
// several rows and the repeats are dropped, so every item stays visible.
import type { ComponentPropsWithoutRef, ReactNode } from 'react';
import { cn } from './utils';

interface MarqueeProps extends ComponentPropsWithoutRef<'div'> {
  className?: string;
  reverse?: boolean;
  pauseOnHover?: boolean;
  children: ReactNode;
  repeat?: number;
}

export function Marquee({ className, reverse = false, pauseOnHover = false, children, repeat = 4, ...props }: MarqueeProps) {
  return (
    <div {...props} className={cn('group flex flex-row gap-(--gap) overflow-hidden p-2 [--duration:40s] [--gap:1rem] motion-reduce:justify-center', className)}>
      {Array(repeat)
        .fill(0)
        .map((_, i) => (
          <div
            key={i}
            aria-hidden={i > 0 ? true : undefined}
            className={cn('animate-marquee flex shrink-0 flex-row justify-around gap-(--gap)', {
              'group-hover:[animation-play-state:paused]': pauseOnHover,
              '[animation-direction:reverse]': reverse,
              'motion-reduce:shrink motion-reduce:animate-none motion-reduce:flex-wrap motion-reduce:justify-center': i === 0,
              'motion-reduce:hidden': i > 0,
            })}
          >
            {children}
          </div>
        ))}
    </div>
  );
}
