// Ported from Magic UI (MIT): https://magicui.design/docs/components/animated-grid-pattern
// House adaptation: under prefers-reduced-motion only the static grid renders.
// MotionConfig reducedMotion="user" keeps opacity animations running, so the
// flickering squares are dropped explicitly instead.
import { useCallback, useEffect, useId, useRef, useState, type ComponentPropsWithoutRef } from 'react';
import { domAnimation, LazyMotion, useReducedMotion } from 'motion/react';
import * as m from 'motion/react-m';
import { cn } from './utils';

export interface AnimatedGridPatternProps extends ComponentPropsWithoutRef<'svg'> {
  width?: number;
  height?: number;
  x?: number;
  y?: number;
  strokeDasharray?: number;
  numSquares?: number;
  maxOpacity?: number;
  duration?: number;
  repeatDelay?: number;
}

type Square = {
  id: number;
  pos: [number, number];
  iteration: number;
};

export function AnimatedGridPattern({
  width = 40,
  height = 40,
  x = -1,
  y = -1,
  strokeDasharray = 0,
  numSquares = 50,
  className,
  maxOpacity = 0.5,
  duration = 4,
  repeatDelay = 0.5,
  ...props
}: AnimatedGridPatternProps) {
  const id = useId();
  const reduceMotion = useReducedMotion();
  const containerRef = useRef<SVGSVGElement | null>(null);
  const [dimensions, setDimensions] = useState({ width: 0, height: 0 });
  const [squares, setSquares] = useState<Array<Square>>([]);

  const getPos = useCallback((): [number, number] => {
    return [Math.floor((Math.random() * dimensions.width) / width), Math.floor((Math.random() * dimensions.height) / height)];
  }, [dimensions.height, dimensions.width, height, width]);

  const generateSquares = useCallback(
    (count: number) => Array.from({ length: count }, (_, i) => ({ id: i, pos: getPos(), iteration: 0 })),
    [getPos],
  );

  const updateSquarePosition = useCallback(
    (squareId: number) => {
      const pos = getPos();
      setSquares((currentSquares) => currentSquares.map((square) =>
        square.id === squareId ? { ...square, pos, iteration: square.iteration + 1 } : square,
      ));
    },
    [getPos],
  );

  useEffect(() => {
    if (dimensions.width && dimensions.height && !reduceMotion) {
      setSquares(generateSquares(numSquares));
    }
  }, [dimensions.width, dimensions.height, generateSquares, numSquares, reduceMotion]);

  useEffect(() => {
    const element = containerRef.current;
    if (!element) return;

    const observer = new ResizeObserver(([entry]) => {
      if (!entry) return;
      const { width, height } = entry.contentRect;
      setDimensions((currentDimensions) => {
        if (currentDimensions.width === width && currentDimensions.height === height) {
          return currentDimensions;
        }
        return { width, height };
      });
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  return (
    <svg
      ref={containerRef}
      aria-hidden="true"
      className={cn('pointer-events-none absolute inset-0 h-full w-full fill-night-edge/30 stroke-night-edge', className)}
      {...props}
    >
      <defs>
        <pattern id={id} width={width} height={height} patternUnits="userSpaceOnUse" x={x} y={y}>
          <path d={`M.5 ${height}V.5H${width}`} fill="none" strokeDasharray={strokeDasharray} />
        </pattern>
      </defs>
      <rect width="100%" height="100%" fill={`url(#${id})`} />
      <svg x={x} y={y} className="overflow-visible">
        {!reduceMotion && (
          <LazyMotion features={domAnimation}>
            {squares.map(({ pos: [squareX, squareY], id, iteration }, index) => (
              <m.rect
                initial={{ opacity: 0 }}
                animate={{ opacity: maxOpacity }}
                transition={{ duration, repeat: 1, delay: index * 0.1, repeatType: 'reverse', repeatDelay }}
                onAnimationComplete={() => updateSquarePosition(id)}
                key={`${id}-${iteration}`}
                width={width - 1}
                height={height - 1}
                x={squareX * width + 1}
                y={squareY * height + 1}
                fill="currentColor"
                strokeWidth="0"
              />
            ))}
          </LazyMotion>
        )}
      </svg>
    </svg>
  );
}
