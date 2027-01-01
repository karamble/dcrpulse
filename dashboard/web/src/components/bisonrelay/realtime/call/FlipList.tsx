// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { Component, createRef, type ReactNode } from 'react';

type Rects = Map<string, DOMRect>;

const measure = (list: HTMLElement | null): Rects => {
  const rects: Rects = new Map();
  for (const el of Array.from(list?.children ?? []) as HTMLElement[]) {
    const key = el.dataset.flipKey;
    if (key) rects.set(key, el.getBoundingClientRect());
  }
  return rects;
};

export const reducedMotion = () =>
  typeof window.matchMedia === 'function' &&
  window.matchMedia('(prefers-reduced-motion: reduce)').matches;

const still = (a: DOMRect, b: DOMRect) =>
  Math.abs(a.left - b.left) < 1 &&
  Math.abs(a.top - b.top) < 1 &&
  Math.abs(a.width - b.width) < 1 &&
  Math.abs(a.height - b.height) < 1;

// FlipList glides its children (each carrying data-flip-key) from where they
// were drawn to where a new order or size puts them. A class, because only
// getSnapshotBeforeUpdate can read positions before React moves the nodes.
export class FlipList extends Component<{ label: string; className?: string; children: ReactNode }> {
  private list = createRef<HTMLUListElement>();

  getSnapshotBeforeUpdate(): Rects {
    return measure(this.list.current);
  }

  componentDidUpdate(_prevProps: unknown, _prevState: unknown, before?: Rects) {
    const list = this.list.current;
    if (!list || !before || reducedMotion()) return;
    for (const el of Array.from(list.children) as HTMLElement[]) {
      if (typeof el.animate !== 'function') return;
      const from = before.get(el.dataset.flipKey ?? '');
      el.getAnimations().forEach((a) => a.cancel());
      if (!from) {
        if (before.size > 0) {
          el.animate([{ opacity: 0, transform: 'scale(0.94)' }, { opacity: 1, transform: 'none' }], {
            duration: 220,
            easing: 'ease-out',
          });
        }
        continue;
      }
      const to = el.getBoundingClientRect();
      if (!to.width || !to.height || still(from, to)) continue;
      const invert = `translate(${from.left - to.left}px, ${from.top - to.top}px) scale(${
        from.width / to.width
      }, ${from.height / to.height})`;
      el.animate(
        [
          { transformOrigin: '0 0', transform: invert },
          { transformOrigin: '0 0', transform: 'none' },
        ],
        { duration: 320, easing: 'cubic-bezier(0.2, 0, 0, 1)' },
      );
    }
  }

  render() {
    return (
      <ul ref={this.list} aria-label={this.props.label} className={this.props.className}>
        {this.props.children}
      </ul>
    );
  }
}
