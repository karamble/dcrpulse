// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { McpHelpModal } from './McpHelpModal';

afterEach(cleanup);

describe('McpHelpModal', () => {
  it('forwards the port of the connect URL, with or without a path', () => {
    for (const [url, port] of [
      ['http://<ip address>:18090', '18090'],
      ['https://<ip address>:18891/mcp/<bot-uid>', '18891'],
    ]) {
      render(<McpHelpModal title="Connect" agentName="dcrpulse" connectUrl={url} onClose={() => {}} />);
      expect(screen.getByText(`ssh -L ${port}:127.0.0.1:${port} user@host`)).toBeTruthy();
      cleanup();
    }
  });
});
