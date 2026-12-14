// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useRef } from 'react';

const COUNT_PREFIX = /^\(\d+\+?\) /;

// useUnreadTitle puts the unread count in front of the page title, so it shows
// on the browser tab while another tab is in front.
export const useUnreadTitle = (count: number): void => {
  const base = useRef(document.title.replace(COUNT_PREFIX, ''));
  useEffect(() => {
    const title = base.current;
    document.title = count > 0 ? `(${count > 99 ? '99+' : count}) ${title}` : title;
    return () => {
      document.title = title;
    };
  }, [count]);
};
