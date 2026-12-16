import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { ArrowRight, Clock } from 'lucide-react';
import { getWalletTransactions, WalletTransaction } from '../services/api';
import { calculateTicketMaturity } from '../services/ticketService';
import { MaturityBar } from './MaturityBar';
import { DexRecentWhen, TxCategoryIcon, formatTxAmount, isFoldedTx, txAmountColor, txCategoryLabel } from './walletTxFormat';
import { Spinner } from './common/Spinner';
import { CardHeader } from './common/CardHeader';

const RECENT_LIMIT = 5;
// Folded DEX splits are skipped, so fetch a few more rows than are shown.
const RECENT_FETCH = 10;

export const RecentTransactions = ({ hideViewAll = false }: { hideViewAll?: boolean } = {}) => {
  const [transactions, setTransactions] = useState<WalletTransaction[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const data = await getWalletTransactions(RECENT_FETCH);
        if (!cancelled) {
          setTransactions(data.transactions.filter((tx) => !isFoldedTx(tx)).slice(0, RECENT_LIMIT));
          setError(null);
        }
      } catch (err) {
        if (!cancelled) {
          console.error('Error fetching recent transactions:', err);
          setError('Failed to load recent transactions');
        }
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  return (
    <div className="p-6 rounded-xl bg-gradient-card border border-border/50">
      <CardHeader
        icon={Clock}
        variant="section"
        title="Recent Transactions"
        subtitle="Latest wallet activity"
        actions={
          !hideViewAll && (
            <Link
              to="/wallet/transactions/history"
              className="flex items-center gap-1 text-sm text-primary hover:underline"
            >
              View all
              <ArrowRight className="h-4 w-4" />
            </Link>
          )
        }
        className="mb-6"
      />

      {loading ? (
        <div className="flex items-center justify-center py-8">
          <Spinner className="h-6 w-6" />
        </div>
      ) : error ? (
        <p className="text-center py-8 text-muted-foreground">{error}</p>
      ) : transactions.length === 0 ? (
        <p className="text-center py-8 text-muted-foreground">No transactions yet</p>
      ) : (
        <div className="space-y-2">
          {transactions.map((tx, index) => (
            <Link
              key={`${tx.txid}-${tx.vout}-${index}`}
              to={`/explorer/tx/${tx.txid}`}
              className="flex flex-col gap-2 p-3 rounded-lg bg-background/50 hover:bg-background transition-colors border border-border/30 hover:border-primary/30"
            >
              <div className="flex items-center justify-between w-full">
                <div className="flex items-center gap-3 min-w-0 flex-1">
                  <div className="flex-shrink-0"><TxCategoryIcon tx={tx} className="h-4 w-4" /></div>
                  <div className="min-w-0">
                    <div className="font-medium text-sm truncate">{txCategoryLabel(tx)}</div>
                    <DexRecentWhen tx={tx} />
                  </div>
                </div>
                <div className={`text-sm font-semibold ml-3 whitespace-nowrap ${txAmountColor(tx)}`}>
                  {formatTxAmount(tx.amount, true)}
                </div>
              </div>
              {tx.txType === 'vote' && (
                <MaturityBar
                  blocksRemaining={tx.blocksUntilSpendable}
                  className="ml-7 max-w-[180px]"
                />
              )}
              {tx.txType === 'ticket' && tx.confirmations > 0 && calculateTicketMaturity(tx).isImmature && (
                <MaturityBar
                  blocksRemaining={calculateTicketMaturity(tx).blocksUntilMature}
                  pendingSuffix="to live"
                  className="ml-7 max-w-[180px]"
                />
              )}
            </Link>
          ))}
        </div>
      )}
    </div>
  );
};
