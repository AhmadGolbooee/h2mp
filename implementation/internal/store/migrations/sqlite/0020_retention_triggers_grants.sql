-- Migration 0020: ledger/refund/reversal triggers (SQLite).
-- h2mp:statement
CREATE TRIGGER wallet_ledger_no_update BEFORE UPDATE ON wallet_ledger_entries BEGIN SELECT RAISE(ABORT,'wallet_ledger_entries is append-only'); END;
-- h2mp:statement
CREATE TRIGGER wallet_ledger_no_delete BEFORE DELETE ON wallet_ledger_entries BEGIN SELECT RAISE(ABORT,'wallet_ledger_entries is append-only'); END;
-- h2mp:statement
CREATE TRIGGER refunds_validate_amount_ins BEFORE INSERT ON refunds
WHEN NEW.amount_irr <> (SELECT amount_irr FROM orders WHERE id=NEW.order_id)
BEGIN SELECT RAISE(ABORT,'refund amount must equal full order amount'); END;
-- h2mp:statement
CREATE TRIGGER refunds_validate_amount_upd BEFORE UPDATE OF amount_irr,order_id ON refunds
WHEN NEW.amount_irr <> (SELECT amount_irr FROM orders WHERE id=NEW.order_id)
BEGIN SELECT RAISE(ABORT,'refund amount must equal full order amount'); END;
-- h2mp:statement
CREATE TRIGGER ledger_reversal_cap BEFORE INSERT ON wallet_ledger_entries
WHEN NEW.reversal_of_entry_id IS NOT NULL AND
  (SELECT COALESCE(SUM(ABS(amount_irr)),0) FROM wallet_ledger_entries WHERE reversal_of_entry_id=NEW.reversal_of_entry_id) + ABS(NEW.amount_irr) >
  (SELECT ABS(amount_irr) FROM wallet_ledger_entries WHERE id=NEW.reversal_of_entry_id)
BEGIN SELECT RAISE(ABORT,'reversal exceeds original ledger amount'); END;
