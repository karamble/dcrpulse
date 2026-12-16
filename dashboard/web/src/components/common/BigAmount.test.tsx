// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import { BigAmount } from './BigAmount';

afterEach(cleanup);

it('renders the trailing decimals in their own element', () => {
  const { container } = render(
    <p>
      <BigAmount amount={1234.56789012} extraClassName="small" />
    </p>,
  );
  const p = container.querySelector('p') as HTMLElement;
  expect(p.textContent).toBe('1,234.56789012');
  const extra = p.querySelector('span') as HTMLElement;
  expect(extra.textContent).toBe('789012');
  expect(extra.className).toBe('small');
});
