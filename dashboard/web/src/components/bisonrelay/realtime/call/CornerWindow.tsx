// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useLayoutEffect, useRef, useState, type PointerEvent, type ReactNode } from 'react';
import { reducedMotion } from './FlipList';

// A finger that moved less than this is a tap, not a drag.
const DRAG_START_PX = 8;

// CornerWindow floats a small picture in a corner of its positioned parent and
// keeps it on screen while that scrolls. It can be dragged to any corner;
// a tap calls onSwap.
export const CornerWindow = ({
  speaking,
  onSwap,
  children,
}: {
  speaking: boolean;
  onSwap?: () => void;
  children: ReactNode;
}) => {
  const area = useRef<HTMLDivElement | null>(null);
  const box = useRef<HTMLDivElement | null>(null);
  const press = useRef<{ id: number; x: number; y: number } | null>(null);
  const dragged = useRef(false);
  const droppedAt = useRef<DOMRect | null>(null);
  const [corner, setCorner] = useState({ bottom: true, right: true });
  const [offset, setOffset] = useState<{ x: number; y: number } | null>(null);

  // After a drop the window glides from the finger into its corner.
  useLayoutEffect(() => {
    const from = droppedAt.current;
    const el = box.current;
    droppedAt.current = null;
    if (!from || !el || typeof el.animate !== 'function' || reducedMotion()) return;
    const to = el.getBoundingClientRect();
    el.animate([{ transform: `translate(${from.left - to.left}px, ${from.top - to.top}px)` }, { transform: 'none' }], {
      duration: 220,
      easing: 'cubic-bezier(0.2, 0, 0, 1)',
    });
  });

  const onPointerDown = (e: PointerEvent) => {
    if (!e.isPrimary) return;
    press.current = { id: e.pointerId, x: e.clientX, y: e.clientY };
    dragged.current = false;
  };

  const onPointerMove = (e: PointerEvent) => {
    const p = press.current;
    if (!p || p.id !== e.pointerId) return;
    const x = e.clientX - p.x;
    const y = e.clientY - p.y;
    if (!dragged.current) {
      if (Math.hypot(x, y) < DRAG_START_PX) return;
      dragged.current = true;
      box.current?.setPointerCapture?.(e.pointerId);
    }
    setOffset({ x, y });
  };

  const onPointerEnd = (e: PointerEvent) => {
    if (press.current?.id !== e.pointerId) return;
    press.current = null;
    if (!dragged.current) return;
    // The click that ends a drag comes right after this and must not count.
    setTimeout(() => {
      dragged.current = false;
    }, 0);
    const a = area.current?.getBoundingClientRect();
    const b = box.current?.getBoundingClientRect();
    if (a && b && e.type === 'pointerup') {
      // Only the part of the stage on screen counts for top and bottom.
      const middle = (Math.max(a.top, 0) + Math.min(a.bottom, window.innerHeight)) / 2;
      setCorner({ bottom: b.top + b.height / 2 > middle, right: b.left + b.width / 2 > a.left + a.width / 2 });
    }
    droppedAt.current = b ?? null;
    setOffset(null);
  };

  return (
    <div ref={area} className="pointer-events-none absolute inset-0 z-10 flex flex-col p-3">
      <div
        ref={box}
        role="group"
        aria-label="Corner window"
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={onPointerEnd}
        onPointerCancel={onPointerEnd}
        onClickCapture={(e) => {
          if (!dragged.current) return;
          e.preventDefault();
          e.stopPropagation();
        }}
        style={offset ? { transform: `translate(${offset.x}px, ${offset.y}px)` } : undefined}
        className={`pointer-events-auto sticky w-28 aspect-[3/4] landscape:w-32 landscape:aspect-[4/3] shrink-0 touch-none select-none overflow-hidden rounded-xl border border-border/50 bg-background shadow-xl ${
          corner.bottom ? 'bottom-28 mt-auto' : 'top-2 mb-auto'
        } ${corner.right ? 'self-end' : 'self-start'} ${speaking ? 'ring-2 ring-success' : ''}`}
      >
        {children}
        {onSwap && (
          <button
            type="button"
            aria-label="Swap pictures"
            title="Show this picture large"
            onClick={onSwap}
            className="absolute inset-0"
          />
        )}
      </div>
    </div>
  );
};
