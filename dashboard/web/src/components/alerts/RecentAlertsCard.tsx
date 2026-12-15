// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { Link, useNavigate } from 'react-router-dom';
import { Bell } from 'lucide-react';
import type { AlertEntry } from '../../services/api';
import { useAlertEntries } from '../../hooks/useAlertEntries';
import { AlertRow, alertCategoryRoute } from './AlertRow';
import { CardHeader } from '../common/CardHeader';

const recentFive = (all: AlertEntry[]) => all.slice(0, 5);

// RecentAlertsCard is the quiet-state anchor on the Node page: the pill
// disappears once everything is read, so this card is where alert history
// stays discoverable.
export const RecentAlertsCard = () => {
  const { entries, loading, readOne } = useAlertEntries({ pick: recentFive, pollMs: 60000 });
  const navigate = useNavigate();

  return (
    <div className="p-6 rounded-xl bg-gradient-card border border-border/50 hover:border-primary/20 transition duration-300">
      <CardHeader
        icon={Bell}
        title="Recent Alerts"
        subtitle="Operator events across the stack"
        actions={
          <Link
            to="/alerts"
            className="text-xs text-primary hover:text-primary/80 transition-colors"
          >
            View all
          </Link>
        }
        className="mb-6"
      />
      <div className="rounded-lg border border-border/30 overflow-hidden">
        {loading ? (
          <p className="text-sm text-muted-foreground p-4 text-center">Loading…</p>
        ) : entries.length === 0 ? (
          <p className="text-sm text-muted-foreground p-4 text-center">
            All quiet. Alerts will appear here.
          </p>
        ) : (
          entries.map((e) => (
            <AlertRow
              key={e.id}
              entry={e}
              onRead={readOne}
              onOpen={(entry) => navigate(alertCategoryRoute[entry.category] || '/alerts')}
            />
          ))
        )}
      </div>
    </div>
  );
};
